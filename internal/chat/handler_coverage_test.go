package chat

import (
	"bytes"
	"context"
	"encoding/json"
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

// withChiParams wraps a request with an authenticated user and chi URL params.
func withChiParams(req *http.Request, params map[string]string) *http.Request {
	rctx := chi.NewRouteContext()
	for k, v := range params {
		rctx.URLParams.Add(k, v)
	}
	return req.WithContext(context.WithValue(chatUserCtx(), chi.RouteCtxKey, rctx))
}

// --- Pure helpers ---

func TestParseModelIDHelpers(t *testing.T) {
	tests := []struct {
		in       string
		wantID   string
		wantProv string
	}{
		{"openai/gpt-4", "gpt-4", "openai"},
		{"anthropic/claude-3-5-sonnet", "claude-3-5-sonnet", "anthropic"},
		{"no-slash", "no-slash", ""},
		{"", "", ""},
		{"a/b/c", "b/c", "a"}, // splits on first slash only
	}
	for _, tc := range tests {
		assert.Equal(t, tc.wantID, parseModelID(tc.in), "parseModelID(%q)", tc.in)
		assert.Equal(t, tc.wantProv, parseProviderName(tc.in), "parseProviderName(%q)", tc.in)
	}
}

// --- HandleRenameConversation ---

func TestHandleRenameConversation_Full(t *testing.T) {
	id := uuid.New()

	t.Run("empty title rejected", func(t *testing.T) {
		h := NewHandler(&mockConvStore{}, nil, &mockCheckerChat{allowed: true}, nil)
		body, _ := json.Marshal(map[string]string{"title": ""})
		req := withChiParams(httptest.NewRequest("PATCH", "/conversations/"+id.String()+"/title", bytes.NewReader(body)), map[string]string{"id": id.String()})
		w := httptest.NewRecorder()
		h.HandleRenameConversation(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("forbidden when not allowed", func(t *testing.T) {
		h := NewHandler(&mockConvStore{}, nil, &mockCheckerChat{allowed: false}, nil)
		body, _ := json.Marshal(map[string]string{"title": "New"})
		req := withChiParams(httptest.NewRequest("PATCH", "/conversations/"+id.String()+"/title", bytes.NewReader(body)), map[string]string{"id": id.String()})
		w := httptest.NewRecorder()
		h.HandleRenameConversation(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("renames conversation", func(t *testing.T) {
		h := NewHandler(&mockConvStore{}, nil, &mockCheckerChat{allowed: true}, nil)
		body, _ := json.Marshal(map[string]string{"title": "New Title"})
		req := withChiParams(httptest.NewRequest("PATCH", "/conversations/"+id.String()+"/title", bytes.NewReader(body)), map[string]string{"id": id.String()})
		w := httptest.NewRecorder()
		h.HandleRenameConversation(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "New Title")
	})
}

// --- HandleForkConversation ---

func TestHandleForkConversation_Full(t *testing.T) {
	id := uuid.New()

	t.Run("forbidden when not allowed", func(t *testing.T) {
		h := NewHandler(&mockConvStore{}, nil, &mockCheckerChat{allowed: false}, nil)
		req := withChiParams(httptest.NewRequest("POST", "/conversations/"+id.String()+"/fork", bytes.NewReader([]byte("{}"))), map[string]string{"id": id.String()})
		w := httptest.NewRecorder()
		h.HandleForkConversation(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("invalid from_message_id", func(t *testing.T) {
		h := NewHandler(&mockConvStore{}, nil, &mockCheckerChat{allowed: true}, nil)
		body, _ := json.Marshal(map[string]string{"from_message_id": "not-a-uuid"})
		req := withChiParams(httptest.NewRequest("POST", "/conversations/"+id.String()+"/fork", bytes.NewReader(body)), map[string]string{"id": id.String()})
		w := httptest.NewRecorder()
		h.HandleForkConversation(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("store error", func(t *testing.T) {
		store := &mockConvStore{forkErr: errors.New("fork failed")}
		h := NewHandler(store, nil, &mockCheckerChat{allowed: true}, nil)
		req := withChiParams(httptest.NewRequest("POST", "/conversations/"+id.String()+"/fork", bytes.NewReader([]byte("{}"))), map[string]string{"id": id.String()})
		w := httptest.NewRecorder()
		h.HandleForkConversation(w, req)
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})

	t.Run("forks conversation with message count", func(t *testing.T) {
		forked := &models.Conversation{ID: uuid.New(), Title: "Test (fork)"}
		store := &mockConvStore{forkConv: forked, forkCount: 3}
		h := NewHandler(store, nil, &mockCheckerChat{allowed: true}, nil)
		req := withChiParams(httptest.NewRequest("POST", "/conversations/"+id.String()+"/fork", bytes.NewReader([]byte("{}"))), map[string]string{"id": id.String()})
		w := httptest.NewRecorder()
		h.HandleForkConversation(w, req)
		assert.Equal(t, http.StatusCreated, w.Code)
		assert.Contains(t, w.Body.String(), `"message_count":3`)
	})
}

// --- HandleMoveToWorkspace ---

func TestHandleMoveToWorkspace(t *testing.T) {
	id := uuid.New()
	wsID := uuid.New()

	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(&mockConvStore{}, nil, newMockChecker(), nil)
		req := httptest.NewRequest("POST", "/conversations/"+id.String()+"/workspace", nil)
		w := httptest.NewRecorder()
		h.HandleMoveToWorkspace(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("forbidden when not allowed", func(t *testing.T) {
		h := NewHandler(&mockConvStore{}, nil, &mockCheckerChat{allowed: false}, nil)
		body, _ := json.Marshal(MoveToWorkspaceRequest{WorkspaceID: wsID.String()})
		req := withChiParams(httptest.NewRequest("POST", "/conversations/"+id.String()+"/workspace", bytes.NewReader(body)), map[string]string{"id": id.String()})
		w := httptest.NewRecorder()
		h.HandleMoveToWorkspace(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("invalid workspace_id", func(t *testing.T) {
		h := NewHandler(&mockConvStore{}, nil, &mockCheckerChat{allowed: true}, nil)
		body, _ := json.Marshal(MoveToWorkspaceRequest{WorkspaceID: "not-a-uuid"})
		req := withChiParams(httptest.NewRequest("POST", "/conversations/"+id.String()+"/workspace", bytes.NewReader(body)), map[string]string{"id": id.String()})
		w := httptest.NewRecorder()
		h.HandleMoveToWorkspace(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("moves conversation", func(t *testing.T) {
		store := &mockConvStore{convs: map[uuid.UUID]*models.Conversation{id: {ID: id}}}
		h := NewHandler(store, nil, &mockCheckerChat{allowed: true}, nil)
		body, _ := json.Marshal(MoveToWorkspaceRequest{WorkspaceID: wsID.String()})
		req := withChiParams(httptest.NewRequest("POST", "/conversations/"+id.String()+"/workspace", bytes.NewReader(body)), map[string]string{"id": id.String()})
		w := httptest.NewRecorder()
		h.HandleMoveToWorkspace(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "moved")
	})
}

// --- HandleListModels ---

type mockModelLister struct {
	models []*EnabledModelResponse
	err    error
}

func (m *mockModelLister) ListEnabledModels(ctx context.Context) ([]*EnabledModelResponse, error) {
	return m.models, m.err
}

func TestHandleListModels(t *testing.T) {
	t.Run("nil lister returns empty set", func(t *testing.T) {
		h := NewHandler(&mockConvStore{}, nil, newMockChecker(), nil)
		req := httptest.NewRequest("GET", "/models", nil)
		w := httptest.NewRecorder()
		h.HandleListModels(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), `"models":[]`)
	})

	t.Run("lister error degrades to empty set", func(t *testing.T) {
		lister := &mockModelLister{err: errors.New("db down")}
		h := NewHandler(&mockConvStore{}, nil, newMockChecker(), lister)
		req := httptest.NewRequest("GET", "/models", nil)
		w := httptest.NewRecorder()
		h.HandleListModels(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), `"models":[]`)
	})

	t.Run("returns enabled models", func(t *testing.T) {
		lister := &mockModelLister{models: []*EnabledModelResponse{
			{ID: "openai/gpt-4", Name: "GPT-4", Provider: "openai"},
		}}
		h := NewHandler(&mockConvStore{}, nil, newMockChecker(), lister)
		req := httptest.NewRequest("GET", "/models", nil)
		w := httptest.NewRecorder()
		h.HandleListModels(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "openai/gpt-4")
	})
}

// --- HandleList with ReBAC-provided IDs ---

func TestHandleList_WithResourceIDs(t *testing.T) {
	convID := uuid.New()
	// checker returns specific IDs, forcing the GetByIDs path
	checker := &mockCheckerChat{allowed: true, ids: []string{convID.String(), "not-a-uuid"}}
	h := NewHandler(&mockConvStore{}, nil, checker, nil)
	req := httptest.NewRequest("GET", "/conversations", nil)
	req = req.WithContext(chatUserCtx())
	w := httptest.NewRecorder()
	h.HandleList(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "conversations")
}

// --- recordUsage provider/model parsing ---

type capturingRecorder struct {
	provider string
	model    string
	err      error
}

func (c *capturingRecorder) Record(ctx context.Context, userID uuid.UUID, workspaceID *uuid.UUID, providerName, modelID string, conversationID, messageID uuid.UUID, inputTokens, outputTokens int) error {
	c.provider = providerName
	c.model = modelID
	return c.err
}
func (c *capturingRecorder) ValidatePricing(ctx context.Context, fullModelID string) error {
	return nil
}
func (c *capturingRecorder) GetUserBudget(ctx context.Context, userID uuid.UUID) (*float64, int, float64, error) {
	return nil, 0, 0, nil
}
func (c *capturingRecorder) GetActiveOverrideAmount(ctx context.Context, userID uuid.UUID) (*float64, error) {
	return nil, nil
}

func TestRecordUsage_ModelParsing(t *testing.T) {
	conv := &models.Conversation{ID: uuid.New()}

	tests := []struct {
		name         string
		fullModelID  string
		wantProvider string
		wantModel    string
	}{
		{"real provider prefix", "openai/gpt-4", "openai", "gpt-4"},
		{"gemini models prefix keeps empty provider", "models/gemini-2.5-flash", "", "models/gemini-2.5-flash"},
		{"no slash keeps empty provider", "tinyllama:latest", "", "tinyllama:latest"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := &capturingRecorder{}
			recordUsage(context.Background(), rec, uuid.New(), conv, uuid.New(), 10, 20, tc.fullModelID)
			assert.Equal(t, tc.wantProvider, rec.provider)
			assert.Equal(t, tc.wantModel, rec.model)
		})
	}

	t.Run("record error is swallowed (best-effort)", func(t *testing.T) {
		rec := &capturingRecorder{err: errors.New("db down")}
		// Should not panic and returns nothing even on error
		recordUsage(context.Background(), rec, uuid.New(), conv, uuid.New(), 1, 1, "openai/gpt-4")
		assert.Equal(t, "openai", rec.provider)
	})
}

// --- HandleInsertMessage ---

func TestHandleInsertMessage(t *testing.T) {
	convID := uuid.New()
	newHandler := func(msgStore MessageStoreInterface, allowed bool) *MessageHandler {
		return NewMessageHandler(msgStore, &mockConvStore{}, nil, &mockCheckerChat{allowed: allowed}, nil, nil)
	}

	t.Run("unauthorized", func(t *testing.T) {
		h := newHandler(&mockMsgStore{}, true)
		req := httptest.NewRequest("POST", "/conversations/"+convID.String()+"/messages/insert", nil)
		w := httptest.NewRecorder()
		h.HandleInsertMessage(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid body", func(t *testing.T) {
		h := newHandler(&mockMsgStore{}, true)
		req := withChiParams(httptest.NewRequest("POST", "/x", bytes.NewReader([]byte("bad"))), map[string]string{"id": convID.String()})
		w := httptest.NewRecorder()
		h.HandleInsertMessage(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid role", func(t *testing.T) {
		h := newHandler(&mockMsgStore{}, true)
		body, _ := json.Marshal(map[string]string{"content": "hi", "role": "robot"})
		req := withChiParams(httptest.NewRequest("POST", "/x", bytes.NewReader(body)), map[string]string{"id": convID.String()})
		w := httptest.NewRecorder()
		h.HandleInsertMessage(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("forbidden without edit permission", func(t *testing.T) {
		h := newHandler(&mockMsgStore{}, false)
		body, _ := json.Marshal(map[string]string{"content": "hi", "role": "user"})
		req := withChiParams(httptest.NewRequest("POST", "/x", bytes.NewReader(body)), map[string]string{"id": convID.String()})
		w := httptest.NewRecorder()
		h.HandleInsertMessage(w, req)
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("store error", func(t *testing.T) {
		h := newHandler(&mockMsgStore{createErr: errors.New("db down")}, true)
		body, _ := json.Marshal(map[string]string{"content": "hi", "role": "assistant"})
		req := withChiParams(httptest.NewRequest("POST", "/x", bytes.NewReader(body)), map[string]string{"id": convID.String()})
		w := httptest.NewRecorder()
		h.HandleInsertMessage(w, req)
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})

	t.Run("inserts message", func(t *testing.T) {
		h := newHandler(&mockMsgStore{}, true)
		body, _ := json.Marshal(map[string]string{"content": "hello", "role": "system"})
		req := withChiParams(httptest.NewRequest("POST", "/x", bytes.NewReader(body)), map[string]string{"id": convID.String()})
		w := httptest.NewRecorder()
		h.HandleInsertMessage(w, req)
		assert.Equal(t, http.StatusCreated, w.Code)
		assert.Contains(t, w.Body.String(), "hello")
	})
}

// --- HandleDeleteMessage ---

func TestHandleDeleteMessage_Full(t *testing.T) {
	convID := uuid.New()
	msgID := uuid.New()

	t.Run("invalid message id", func(t *testing.T) {
		h := NewMessageHandler(&mockMsgStore{}, &mockConvStore{}, nil, &mockCheckerChat{allowed: true}, nil, nil)
		req := withChiParams(httptest.NewRequest("DELETE", "/x", nil), map[string]string{"id": convID.String(), "messageId": "bad"})
		w := httptest.NewRecorder()
		h.HandleDeleteMessage(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("forbidden without edit permission", func(t *testing.T) {
		h := NewMessageHandler(&mockMsgStore{}, &mockConvStore{}, nil, &mockCheckerChat{allowed: false}, nil, nil)
		req := withChiParams(httptest.NewRequest("DELETE", "/x", nil), map[string]string{"id": convID.String(), "messageId": msgID.String()})
		w := httptest.NewRecorder()
		h.HandleDeleteMessage(w, req)
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("soft-deletes message", func(t *testing.T) {
		h := NewMessageHandler(&mockMsgStore{}, &mockConvStore{}, nil, &mockCheckerChat{allowed: true}, nil, nil)
		req := withChiParams(httptest.NewRequest("DELETE", "/x", nil), map[string]string{"id": convID.String(), "messageId": msgID.String()})
		w := httptest.NewRecorder()
		h.HandleDeleteMessage(w, req)
		assert.Equal(t, http.StatusNoContent, w.Code)
	})
}

// --- HandleUpdateMode (attachment) ---

func TestAttachmentHandler_UpdateMode(t *testing.T) {
	convID := uuid.New()
	attID := uuid.New()
	newAttStore := func() *mockAttachmentStore {
		return &mockAttachmentStore{atts: map[uuid.UUID]*models.Attachment{
			attID: {ID: attID, ConversationID: convID, Mode: "full"},
		}}
	}

	t.Run("unauthorized", func(t *testing.T) {
		h := NewAttachmentHandler(newAttStore(), newMockChecker(), "")
		req := httptest.NewRequest("PATCH", "/x", nil)
		w := httptest.NewRecorder()
		h.HandleUpdateMode(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid attachment id", func(t *testing.T) {
		h := NewAttachmentHandler(newAttStore(), newMockChecker(), "")
		req := withChiParams(httptest.NewRequest("PATCH", "/x", bytes.NewReader([]byte("{}"))),
			map[string]string{"id": convID.String(), "attachmentId": "bad"})
		w := httptest.NewRecorder()
		h.HandleUpdateMode(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid body", func(t *testing.T) {
		h := NewAttachmentHandler(newAttStore(), newMockChecker(), "")
		req := withChiParams(httptest.NewRequest("PATCH", "/x", bytes.NewReader([]byte("not-json"))),
			map[string]string{"id": convID.String(), "attachmentId": attID.String()})
		w := httptest.NewRecorder()
		h.HandleUpdateMode(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid mode value", func(t *testing.T) {
		h := NewAttachmentHandler(newAttStore(), newMockChecker(), "")
		body, _ := json.Marshal(map[string]string{"mode": "bogus"})
		req := withChiParams(httptest.NewRequest("PATCH", "/x", bytes.NewReader(body)),
			map[string]string{"id": convID.String(), "attachmentId": attID.String()})
		w := httptest.NewRecorder()
		h.HandleUpdateMode(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("attachment not found", func(t *testing.T) {
		h := NewAttachmentHandler(&mockAttachmentStore{atts: map[uuid.UUID]*models.Attachment{}}, newMockChecker(), "")
		body, _ := json.Marshal(map[string]string{"mode": "rag"})
		req := withChiParams(httptest.NewRequest("PATCH", "/x", bytes.NewReader(body)),
			map[string]string{"id": convID.String(), "attachmentId": attID.String()})
		w := httptest.NewRecorder()
		h.HandleUpdateMode(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("conversation mismatch is not found", func(t *testing.T) {
		store := &mockAttachmentStore{atts: map[uuid.UUID]*models.Attachment{
			attID: {ID: attID, ConversationID: uuid.New(), Mode: "full"},
		}}
		h := NewAttachmentHandler(store, newMockChecker(), "")
		body, _ := json.Marshal(map[string]string{"mode": "rag"})
		req := withChiParams(httptest.NewRequest("PATCH", "/x", bytes.NewReader(body)),
			map[string]string{"id": convID.String(), "attachmentId": attID.String()})
		w := httptest.NewRecorder()
		h.HandleUpdateMode(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("updates mode", func(t *testing.T) {
		store := newAttStore()
		h := NewAttachmentHandler(store, newMockChecker(), "")
		body, _ := json.Marshal(map[string]string{"mode": "rag"})
		req := withChiParams(httptest.NewRequest("PATCH", "/x", bytes.NewReader(body)),
			map[string]string{"id": convID.String(), "attachmentId": attID.String()})
		w := httptest.NewRecorder()
		h.HandleUpdateMode(w, req)
		assert.Equal(t, http.StatusNoContent, w.Code)
		require.Equal(t, "rag", store.atts[attID].Mode, "mode should be persisted")
	})
}
