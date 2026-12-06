package sharing

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockShareStore struct {
	links map[uuid.UUID]*models.SharedLink
}

func (m *mockShareStore) Create(ctx context.Context, link *models.SharedLink) error {
	if m.links == nil {
		m.links = make(map[uuid.UUID]*models.SharedLink)
	}
	link.ID = uuid.New()
	link.CreatedAt = time.Now()
	m.links[link.ID] = link
	return nil
}

func (m *mockShareStore) GetByID(ctx context.Context, id uuid.UUID) (*models.SharedLink, error) {
	link, ok := m.links[id]
	if !ok {
		return nil, fmt.Errorf("shared link not found")
	}
	return link, nil
}

func (m *mockShareStore) GetByToken(ctx context.Context, token string) (*models.SharedLink, error) {
	for _, link := range m.links {
		if link.Token == token {
			return link, nil
		}
	}
	return nil, fmt.Errorf("shared link not found")
}

func (m *mockShareStore) ListByConversation(ctx context.Context, conversationID uuid.UUID) ([]*models.SharedLink, error) {
	var result []*models.SharedLink
	for _, link := range m.links {
		if link.ConversationID == conversationID {
			result = append(result, link)
		}
	}
	return result, nil
}

func (m *mockShareStore) Delete(ctx context.Context, id uuid.UUID) error {
	delete(m.links, id)
	return nil
}

type mockChecker struct{ denyAll bool }

func (m *mockChecker) Check(ctx context.Context, req rebac.CheckRequest) (bool, error) {
	return !m.denyAll, nil
}

func (m *mockChecker) LookupResources(ctx context.Context, req rebac.LookupRequest) (*rebac.LookupResult, error) {
	return &rebac.LookupResult{}, nil
}

func (m *mockChecker) LookupSubjects(ctx context.Context, req rebac.LookupRequest) ([]string, error) {
	return nil, nil
}

func (m *mockChecker) WriteRelationships(ctx context.Context, updates []rebac.RelationshipUpdate) error {
	return nil
}

func (m *mockChecker) ReadRelationships(ctx context.Context, req rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

func (m *mockChecker) CheckBulk(_ context.Context, _ []rebac.CheckRequest) ([]bool, error) {
	return nil, nil
}

func authContext() context.Context {
	return auth.WithUser(context.Background(), &models.User{
		ID:          uuid.New(),
		Email:       "test@example.com",
		DisplayName: "Test User",
	})
}

func TestHandler_CreateShare(t *testing.T) {
	store := &mockShareStore{}
	handler := NewHandler(store, &mockChecker{})

	conversationID := uuid.New()
	reqBody := CreateShareRequest{
		Visibility: "public",
	}
	body, _ := json.Marshal(reqBody)

	req := httptest.NewRequest(http.MethodPost, "/conversations/"+conversationID.String()+"/share", bytes.NewReader(body))
	req = req.WithContext(authContext())

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", conversationID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	handler.HandleCreateShare(rr, req)

	assert.Equal(t, http.StatusCreated, rr.Code)

	var resp struct {
		Link *models.SharedLink `json:"link"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.NotEmpty(t, resp.Link.Token)
	assert.Equal(t, conversationID, resp.Link.ConversationID)
	assert.Equal(t, "public", resp.Link.Visibility)
}

func TestHandler_ListShares(t *testing.T) {
	store := &mockShareStore{}
	handler := NewHandler(store, &mockChecker{})

	conversationID := uuid.New()

	// Create a share link
	link := &models.SharedLink{
		ConversationID: conversationID,
		Token:          "test-token",
		Visibility:     "public",
	}
	store.Create(context.Background(), link)

	req := httptest.NewRequest(http.MethodGet, "/conversations/"+conversationID.String()+"/shares", nil)
	req = req.WithContext(authContext())

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", conversationID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	handler.HandleListShares(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)

	var resp struct {
		Links []*models.SharedLink `json:"links"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Len(t, resp.Links, 1)
}

func TestHandler_RevokeShare(t *testing.T) {
	store := &mockShareStore{}
	handler := NewHandler(store, &mockChecker{})

	linkID := uuid.New()
	store.links = map[uuid.UUID]*models.SharedLink{
		linkID: {
			ID:    linkID,
			Token: "to-revoke",
		},
	}

	req := httptest.NewRequest(http.MethodDelete, "/shares/"+linkID.String(), nil)
	req = req.WithContext(authContext())

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", linkID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	handler.HandleRevokeShare(rr, req)

	assert.Equal(t, http.StatusNoContent, rr.Code)
	assert.Len(t, store.links, 0)
}

func TestHandler_RevokeShare_Denied(t *testing.T) {
	store := &mockShareStore{}
	// Checker denies: caller is not authorized to revoke this share link.
	handler := NewHandler(store, &mockChecker{denyAll: true})

	linkID := uuid.New()
	conversationID := uuid.New()
	differentUserID := uuid.New()

	store.links = map[uuid.UUID]*models.SharedLink{
		linkID: {
			ID:             linkID,
			ConversationID: conversationID,
			Token:          "to-revoke",
			CreatedBy:      differentUserID,
		},
	}

	req := httptest.NewRequest(http.MethodDelete, "/shares/"+linkID.String(), nil)
	req = req.WithContext(authContext())

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", linkID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	handler.HandleRevokeShare(rr, req)

	assert.Equal(t, http.StatusForbidden, rr.Code, "revoke must deny non-owners without edit permission")
	assert.Len(t, store.links, 1, "link must not be deleted when revoke is denied")
}

type mockConversationStore struct {
	conversations map[uuid.UUID]*models.Conversation
}

func (m *mockConversationStore) GetByID(ctx context.Context, id uuid.UUID) (*models.Conversation, error) {
	conv, ok := m.conversations[id]
	if !ok {
		return nil, fmt.Errorf("conversation not found")
	}
	return conv, nil
}

type mockMessageStore struct {
	messages map[uuid.UUID][]*models.Message
}

func (m *mockMessageStore) ListByConversation(ctx context.Context, conversationID uuid.UUID, cursor *uuid.UUID, limit int) ([]*models.Message, error) {
	msgs := m.messages[conversationID]
	return msgs, nil
}

func TestHandler_HandleExport_DeniesUnauthorized(t *testing.T) {
	convStore := &mockConversationStore{conversations: make(map[uuid.UUID]*models.Conversation)}
	msgStore := &mockMessageStore{messages: make(map[uuid.UUID][]*models.Message)}
	// Checker denies: caller is not authorized to view this conversation.
	handler := NewHandler(&mockShareStore{}, &mockChecker{denyAll: true})
	handler.WithStores(convStore, msgStore)

	conversationID := uuid.New()
	convStore.conversations[conversationID] = &models.Conversation{ID: conversationID, Title: "Victim", ModelID: "gpt-4"}
	msgStore.messages[conversationID] = []*models.Message{
		{ID: uuid.New(), ConversationID: conversationID, Role: "user", Content: "secret"},
	}

	req := httptest.NewRequest(http.MethodGet, "/conversations/"+conversationID.String()+"/export?format=json", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", conversationID.String())
	ctx := context.WithValue(authContext(), chi.RouteCtxKey, rctx)
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	handler.HandleExport(rr, req)

	assert.Equal(t, http.StatusForbidden, rr.Code, "export must deny callers without conversation view permission")
	assert.NotContains(t, rr.Body.String(), "secret", "must not leak message content on denial")
}

func TestHandler_HandleExport_AllowsAuthorized(t *testing.T) {
	convStore := &mockConversationStore{conversations: make(map[uuid.UUID]*models.Conversation)}
	msgStore := &mockMessageStore{messages: make(map[uuid.UUID][]*models.Message)}
	handler := NewHandler(&mockShareStore{}, &mockChecker{}) // allows
	handler.WithStores(convStore, msgStore)

	conversationID := uuid.New()
	convStore.conversations[conversationID] = &models.Conversation{ID: conversationID, Title: "Mine", ModelID: "gpt-4"}
	msgStore.messages[conversationID] = []*models.Message{
		{ID: uuid.New(), ConversationID: conversationID, Role: "user", Content: "hello"},
	}

	req := httptest.NewRequest(http.MethodGet, "/conversations/"+conversationID.String()+"/export?format=json", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", conversationID.String())
	req = req.WithContext(context.WithValue(authContext(), chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	handler.HandleExport(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestHandler_HandlePublicView_Success(t *testing.T) {
	shareStore := &mockShareStore{}
	convStore := &mockConversationStore{
		conversations: make(map[uuid.UUID]*models.Conversation),
	}
	msgStore := &mockMessageStore{
		messages: make(map[uuid.UUID][]*models.Message),
	}
	handler := NewHandler(shareStore, &mockChecker{})
	handler.WithStores(convStore, msgStore)

	conversationID := uuid.New()
	token := "public-token-123"

	// Create public share link
	shareLink := &models.SharedLink{
		ID:             uuid.New(),
		ConversationID: conversationID,
		Token:          token,
		Visibility:     "public",
		CreatedBy:      uuid.New(),
		CreatedAt:      time.Now(),
	}
	shareStore.Create(context.Background(), shareLink)

	// Create conversation
	conv := &models.Conversation{
		ID:      conversationID,
		Title:   "Test Conversation",
		ModelID: "gpt-4",
	}
	convStore.conversations[conversationID] = conv

	// Create messages
	msgStore.messages[conversationID] = []*models.Message{
		{ID: uuid.New(), ConversationID: conversationID, Role: "user", Content: "Hello"},
		{ID: uuid.New(), ConversationID: conversationID, Role: "assistant", Content: "Hi there"},
	}

	req := httptest.NewRequest(http.MethodGet, "/public/conversations/"+token, nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("token", token)
	req = req.WithContext(context.WithValue(context.Background(), chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	handler.HandlePublicView(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)

	var resp struct {
		Conversation *models.Conversation `json:"conversation"`
		Messages     []*models.Message    `json:"messages"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, conversationID, resp.Conversation.ID)
	assert.Len(t, resp.Messages, 2)
}

func TestHandler_HandlePublicView_AuthenticatedLink_Returns404(t *testing.T) {
	shareStore := &mockShareStore{}
	handler := NewHandler(shareStore, &mockChecker{})

	conversationID := uuid.New()
	token := "auth-only-token"

	// Create authenticated share link
	shareLink := &models.SharedLink{
		ID:             uuid.New(),
		ConversationID: conversationID,
		Token:          token,
		Visibility:     "authenticated",
		CreatedBy:      uuid.New(),
		CreatedAt:      time.Now(),
	}
	shareStore.Create(context.Background(), shareLink)

	req := httptest.NewRequest(http.MethodGet, "/public/conversations/"+token, nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("token", token)
	req = req.WithContext(context.WithValue(context.Background(), chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	handler.HandlePublicView(rr, req)

	assert.Equal(t, http.StatusNotFound, rr.Code)
}

func TestHandler_HandleAuthenticatedView_ServesAuthenticatedLink(t *testing.T) {
	shareStore := &mockShareStore{}
	convStore := &mockConversationStore{conversations: make(map[uuid.UUID]*models.Conversation)}
	msgStore := &mockMessageStore{messages: make(map[uuid.UUID][]*models.Message)}
	handler := NewHandler(shareStore, &mockChecker{})
	handler.WithStores(convStore, msgStore)

	conversationID := uuid.New()
	token := "authed-token"
	convStore.conversations[conversationID] = &models.Conversation{ID: conversationID, Title: "Shared", ModelID: "gpt-4"}
	shareStore.Create(context.Background(), &models.SharedLink{
		ID: uuid.New(), ConversationID: conversationID, Token: token,
		Visibility: "authenticated", CreatedBy: uuid.New(), CreatedAt: time.Now(),
	})

	req := httptest.NewRequest(http.MethodGet, "/shared/"+token, nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("token", token)
	req = req.WithContext(context.WithValue(context.Background(), chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	handler.HandleAuthenticatedView(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
}

// TM-014: a link whose visibility is neither "authenticated" nor "public" (e.g.
// a stale/unknown value) must not be served by the authenticated view.
func TestHandler_HandleAuthenticatedView_RejectsNonShareableVisibility(t *testing.T) {
	shareStore := &mockShareStore{}
	convStore := &mockConversationStore{conversations: make(map[uuid.UUID]*models.Conversation)}
	msgStore := &mockMessageStore{messages: make(map[uuid.UUID][]*models.Message)}
	handler := NewHandler(shareStore, &mockChecker{})
	handler.WithStores(convStore, msgStore)

	conversationID := uuid.New()
	token := "private-token"
	convStore.conversations[conversationID] = &models.Conversation{ID: conversationID, Title: "Secret", ModelID: "gpt-4"}
	msgStore.messages[conversationID] = []*models.Message{
		{ID: uuid.New(), ConversationID: conversationID, Role: "user", Content: "confidential"},
	}
	shareStore.Create(context.Background(), &models.SharedLink{
		ID: uuid.New(), ConversationID: conversationID, Token: token,
		Visibility: "private", CreatedBy: uuid.New(), CreatedAt: time.Now(),
	})

	req := httptest.NewRequest(http.MethodGet, "/shared/"+token, nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("token", token)
	req = req.WithContext(context.WithValue(context.Background(), chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	handler.HandleAuthenticatedView(rr, req)

	assert.Equal(t, http.StatusNotFound, rr.Code)
	assert.NotContains(t, rr.Body.String(), "confidential", "must not leak content for non-shareable links")
}

func TestHandler_PublicView_MinimizesAndScopesMessages(t *testing.T) {
	shareStore := &mockShareStore{}
	convStore := &mockConversationStore{conversations: make(map[uuid.UUID]*models.Conversation)}
	msgStore := &mockMessageStore{messages: make(map[uuid.UUID][]*models.Message)}
	handler := NewHandler(shareStore, &mockChecker{}).WithStores(convStore, msgStore)

	convID, msgID, wsID, ownerID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	token := "scoped-token"
	convStore.conversations[convID] = &models.Conversation{
		ID: convID, Title: "Shared", ModelID: "gpt-4",
		SystemPrompt: "internal secret prompt", WorkspaceID: &wsID, OwnerID: ownerID,
		Metadata: []byte(`{"internal":"metadata"}`),
	}
	msgStore.messages[convID] = []*models.Message{
		{ID: msgID, ConversationID: convID, Role: "user", Content: "first"},
		{ID: uuid.New(), ConversationID: convID, Role: "assistant", Content: "second"},
	}
	require.NoError(t, shareStore.Create(context.Background(), &models.SharedLink{
		ID: uuid.New(), ConversationID: convID, MessageID: &msgID, Token: token,
		Visibility: "public", CreatedBy: ownerID, CreatedAt: time.Now(),
	}))

	req := httptest.NewRequest(http.MethodGet, "/public/conversations/"+token, nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("token", token)
	req = req.WithContext(context.WithValue(context.Background(), chi.RouteCtxKey, rctx))
	rr := httptest.NewRecorder()
	handler.HandlePublicView(rr, req)

	require.Equal(t, http.StatusOK, rr.Code)
	body := rr.Body.Bytes()
	assert.NotContains(t, string(body), "system_prompt")
	assert.NotContains(t, string(body), wsID.String())
	assert.NotContains(t, string(body), "internal secret prompt")
	assert.NotContains(t, string(body), "internal")
	var resp struct {
		Messages []*models.Message `json:"messages"`
	}
	require.NoError(t, json.Unmarshal(body, &resp))
	require.Len(t, resp.Messages, 1)
	assert.Equal(t, msgID, resp.Messages[0].ID)
}
