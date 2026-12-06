package chat

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockMsgStore struct {
	msgs         []*models.Message
	deletedMsgs  []DeletedMessageResult
	createErr    error
	usage        int
	deletedTotal int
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
func (m *mockMsgStore) ListDeletedMessages(ctx context.Context, limit, offset int) ([]DeletedMessageResult, int, error) {
	return m.deletedMsgs, m.deletedTotal, nil
}

type mockUsageStore struct {
	baseBudget         *float64
	resetDay           int
	currentSpend       float64
	overrideUSD        *float64
	validatePricingErr error
	recordCalled       bool
}

func (m *mockUsageStore) Record(ctx context.Context, userID uuid.UUID, workspaceID *uuid.UUID, providerName, modelID string, conversationID, messageID uuid.UUID, inputTokens, outputTokens int) error {
	m.recordCalled = true
	return nil
}

func (m *mockUsageStore) ValidatePricing(ctx context.Context, fullModelID string) error {
	return m.validatePricingErr
}

func (m *mockUsageStore) GetUserBudget(ctx context.Context, userID uuid.UUID) (budget *float64, resetDay int, currentSpend float64, err error) {
	return m.baseBudget, m.resetDay, m.currentSpend, nil
}

func (m *mockUsageStore) GetActiveOverrideAmount(ctx context.Context, userID uuid.UUID) (*float64, error) {
	return m.overrideUSD, nil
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

	t.Run("rejects unpriced model before streaming", func(t *testing.T) {
		id := uuid.New()
		conv := &models.Conversation{ID: id, ModelID: "openai/gpt-4o"}
		store := &mockConvStore{convs: map[uuid.UUID]*models.Conversation{id: conv}}
		usageStore := &mockUsageStore{validatePricingErr: errors.New("pricing not configured")}

		h := NewMessageHandler(&mockMsgStore{}, store, nil, &mockCheckerChat{allowed: true}, nil, nil).
			WithUsageStore(usageStore)

		req := httptest.NewRequest("POST", "/conversations/"+id.String()+"/messages", bytes.NewReader([]byte(`{"content":"hello"}`)))
		req.Header.Set("Accept", "text/event-stream")
		req = req.WithContext(chatUserCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleSendMessage(w, req)

		assert.Equal(t, http.StatusFailedDependency, w.Code)
		assert.Contains(t, w.Body.String(), "MODEL_PRICING_UNCONFIGURED")
		assert.False(t, usageStore.recordCalled)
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

// TestCheckUserBudget_WithOverride verifies budget override integration.
// This tests the complete checkUserBudget flow called by HandleSendMessage (line 222)
// and HandleRegenerateMessage (line 765). Both handlers call checkUserBudget which queries
// GetActiveOverrideAmount from the usage store. This test validates:
// 1. Override amount is retrieved via GetActiveOverrideAmount
// 2. Override takes precedence over base budget
// 3. Budget enforcement uses the correct amount
func TestCheckUserBudget_WithOverride(t *testing.T) {
	t.Run("uses override when active and spend exceeds base budget", func(t *testing.T) {
		baseBudget := 10.0
		overrideBudget := 100.0
		currentSpend := 50.0

		usageStore := &mockUsageStore{
			baseBudget:   &baseBudget,
			resetDay:     1,
			currentSpend: currentSpend,
			overrideUSD:  &overrideBudget,
		}

		exceeded, warning, err := checkUserBudget(context.Background(), usageStore, uuid.New())
		require.NoError(t, err)

		// Should NOT be exceeded because override ($100) > spend ($50)
		// Would be exceeded if base budget ($10) was used
		assert.False(t, exceeded, "Should not exceed when override is active")
		assert.Empty(t, warning, "Should not warn when under 80% of override")
	})

	t.Run("falls back to base budget when no override", func(t *testing.T) {
		baseBudget := 100.0
		currentSpend := 90.0

		usageStore := &mockUsageStore{
			baseBudget:   &baseBudget,
			resetDay:     1,
			currentSpend: currentSpend,
			overrideUSD:  nil,
		}

		exceeded, warning, err := checkUserBudget(context.Background(), usageStore, uuid.New())
		require.NoError(t, err)

		assert.False(t, exceeded)
		assert.Contains(t, warning, "Approaching monthly budget limit")
	})
}

func TestHandleListDeletedMessages(t *testing.T) {
	// Note: Admin-only access is enforced by admin.AdminOnly middleware at route level
	// These handler tests verify business logic assuming auth has passed

	t.Run("returns empty list when no deleted messages", func(t *testing.T) {
		h := NewMessageHandler(&mockMsgStore{deletedMsgs: []DeletedMessageResult{}, deletedTotal: 0}, nil, nil, nil, nil, nil)
		req := httptest.NewRequest("GET", "/admin/messages/deleted", nil)
		w := httptest.NewRecorder()
		h.HandleListDeletedMessages(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), `"messages":[]`)
		assert.Contains(t, w.Body.String(), `"total":0`)
	})

	t.Run("returns deleted messages with pagination", func(t *testing.T) {
		msgID := uuid.New()
		convID := uuid.New()
		deletedMsgs := []DeletedMessageResult{
			{
				ID:                msgID,
				ConversationID:    convID,
				ConversationTitle: "Test Chat",
				Role:              "user",
				Content:           "deleted content",
				DeletedAt:         "2026-04-21T01:00:00Z",
				UserEmail:         "test@example.com",
			},
		}
		h := NewMessageHandler(&mockMsgStore{deletedMsgs: deletedMsgs, deletedTotal: 1}, nil, nil, nil, nil, nil)
		req := httptest.NewRequest("GET", "/admin/messages/deleted?limit=50&offset=0", nil)
		w := httptest.NewRecorder()
		h.HandleListDeletedMessages(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), `"total":1`)
		assert.Contains(t, w.Body.String(), "deleted content")
	})
}
