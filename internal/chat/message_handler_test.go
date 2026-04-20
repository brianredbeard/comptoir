package chat

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
)

type mockMsgStore struct {
	msgs      []*models.Message
	createErr error
	usage     int
}

func (m *mockMsgStore) Create(ctx context.Context, msg *models.Message) error {
	if m.createErr != nil {
		return m.createErr
	}
	msg.ID = uuid.New()
	return nil
}
func (m *mockMsgStore) ListByConversation(ctx context.Context, cid uuid.UUID, cursor *uuid.UUID, limit int) ([]*models.Message, error) {
	return m.msgs, nil
}
func (m *mockMsgStore) BelongsToConversation(ctx context.Context, mid, cid uuid.UUID) (bool, error) {
	return true, nil
}
func (m *mockMsgStore) SoftDelete(ctx context.Context, id uuid.UUID) error { return nil }
func (m *mockMsgStore) GetConversationUsage(ctx context.Context, cid uuid.UUID) (int, error) {
	return m.usage, nil
}

type mockAttStore struct{}

func (m *mockAttStore) GetByID(ctx context.Context, id uuid.UUID) (*models.Attachment, error) {
	return nil, nil
}
func (m *mockAttStore) ListByMessage(ctx context.Context, mid uuid.UUID) ([]*models.Attachment, error) {
	return nil, nil
}
func (m *mockAttStore) LinkToMessage(ctx context.Context, aids []uuid.UUID, mid uuid.UUID) error {
	return nil
}

func newMsgHandler() *MessageHandler {
	return NewMessageHandler(
		&mockMsgStore{},
		&mockConvStore{},
		nil, // registry
		&mockCheckerChat{allowed: true},
		nil, // ragClient
		nil, // limitGetter
	)
}

func TestHandleSendMessage(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := newMsgHandler()
		req := httptest.NewRequest("POST", "/conversations/"+uuid.New().String()+"/messages", nil)
		w := httptest.NewRecorder()
		h.HandleSendMessage(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid conversation ID", func(t *testing.T) {
		h := newMsgHandler()
		req := httptest.NewRequest("POST", "/conversations/bad/messages", bytes.NewReader([]byte("{}")))
		req = req.WithContext(chatUserCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleSendMessage(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("conversation not found", func(t *testing.T) {
		h := newMsgHandler()
		id := uuid.New()
		body := bytes.NewReader([]byte(`{"content":"hello"}`))
		req := httptest.NewRequest("POST", "/conversations/"+id.String()+"/messages", body)
		req = req.WithContext(chatUserCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleSendMessage(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("empty message content", func(t *testing.T) {
		id := uuid.New()
		conv := &models.Conversation{ID: id, ModelID: "openai/gpt-4"}
		store := &mockConvStore{convs: map[uuid.UUID]*models.Conversation{id: conv}}
		h := NewMessageHandler(&mockMsgStore{}, store, nil, &mockCheckerChat{allowed: true}, nil, nil)

		body := bytes.NewReader([]byte(`{"content":""}`))
		req := httptest.NewRequest("POST", "/conversations/"+id.String()+"/messages", body)
		req = req.WithContext(chatUserCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleSendMessage(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestHandleListMessages(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := newMsgHandler()
		req := httptest.NewRequest("GET", "/conversations/"+uuid.New().String()+"/messages", nil)
		w := httptest.NewRecorder()
		h.HandleListMessages(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("lists messages", func(t *testing.T) {
		id := uuid.New()
		conv := &models.Conversation{ID: id}
		store := &mockConvStore{convs: map[uuid.UUID]*models.Conversation{id: conv}}
		msgs := []*models.Message{{ID: uuid.New(), Content: "hello"}}
		h := NewMessageHandler(&mockMsgStore{msgs: msgs}, store, nil, &mockCheckerChat{allowed: true}, nil, nil)

		req := httptest.NewRequest("GET", "/conversations/"+id.String()+"/messages", nil)
		req = req.WithContext(chatUserCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleListMessages(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestHandleDeleteMessage(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := newMsgHandler()
		req := httptest.NewRequest("DELETE", "/conversations/"+uuid.New().String()+"/messages/"+uuid.New().String(), nil)
		w := httptest.NewRecorder()
		h.HandleDeleteMessage(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})
}

func TestHandleGetUsage(t *testing.T) {
	t.Run("returns usage for conversation", func(t *testing.T) {
		id := uuid.New()
		conv := &models.Conversation{ID: id}
		store := &mockConvStore{convs: map[uuid.UUID]*models.Conversation{id: conv}}
		h := NewMessageHandler(&mockMsgStore{usage: 42}, store, nil, &mockCheckerChat{allowed: true}, nil, nil)

		req := httptest.NewRequest("GET", "/conversations/"+id.String()+"/usage", nil)
		req = req.WithContext(chatUserCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleGetUsage(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
	})
}
