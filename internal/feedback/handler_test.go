package feedback

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockChecker is a minimal rebac.Checker for authorizing (or denying) the
// conversation-view gate on vote/flag routes (TM-024).
type mockChecker struct {
	allow bool
}

func (m *mockChecker) Check(context.Context, rebac.CheckRequest) (bool, error) {
	return m.allow, nil
}
func (m *mockChecker) CheckBulk(context.Context, []rebac.CheckRequest) ([]bool, error) {
	return nil, nil
}
func (m *mockChecker) LookupResources(context.Context, rebac.LookupRequest) (*rebac.LookupResult, error) {
	return nil, nil
}
func (m *mockChecker) LookupSubjects(context.Context, rebac.LookupRequest) ([]string, error) {
	return nil, nil
}
func (m *mockChecker) WriteRelationships(context.Context, []rebac.RelationshipUpdate) error {
	return nil
}
func (m *mockChecker) ReadRelationships(context.Context, rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

// allowChecker / denyChecker authorize or reject the conversation-view gate.
func allowChecker() *mockChecker { return &mockChecker{allow: true} }
func denyChecker() *mockChecker  { return &mockChecker{allow: false} }

type mockMessageStore struct{ belongs bool }

func (m *mockMessageStore) BelongsToConversation(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	if m.belongs == false {
		return false, nil
	}
	return true, nil
}

type mockVoteStore struct {
	votes map[string]*models.MessageVote // key: messageID-userID
}

func (m *mockVoteStore) Upsert(ctx context.Context, vote *models.MessageVote) error {
	if m.votes == nil {
		m.votes = make(map[string]*models.MessageVote)
	}
	vote.ID = uuid.New()
	key := vote.MessageID.String() + "-" + vote.UserID.String()
	m.votes[key] = vote
	return nil
}

func (m *mockVoteStore) GetByMessageAndUser(ctx context.Context, messageID, userID uuid.UUID) (*models.MessageVote, error) {
	key := messageID.String() + "-" + userID.String()
	return m.votes[key], nil
}

func (m *mockVoteStore) Delete(ctx context.Context, messageID, userID uuid.UUID) error {
	key := messageID.String() + "-" + userID.String()
	delete(m.votes, key)
	return nil
}

func authContext() context.Context {
	return auth.WithUser(context.Background(), &models.User{
		ID:          uuid.New(),
		Email:       "test@example.com",
		DisplayName: "Test User",
	})
}

func TestHandler_CastVote(t *testing.T) {
	store := &mockVoteStore{}
	handler := NewHandler(store).WithChecker(allowChecker()).WithMessageStore(&mockMessageStore{belongs: true})

	conversationID := uuid.New()
	messageID := uuid.New()

	reqBody := CastVoteRequest{
		Vote: "up",
	}
	body, _ := json.Marshal(reqBody)

	req := httptest.NewRequest(http.MethodPost, "/conversations/"+conversationID.String()+"/messages/"+messageID.String()+"/vote", bytes.NewReader(body))
	req = req.WithContext(authContext())

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", conversationID.String())
	rctx.URLParams.Add("messageId", messageID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	handler.HandleCastVote(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestHandler_GetVote(t *testing.T) {
	store := &mockVoteStore{}
	handler := NewHandler(store).WithChecker(allowChecker()).WithMessageStore(&mockMessageStore{belongs: true})

	conversationID := uuid.New()
	messageID := uuid.New()
	userID := uuid.New()

	// Create a vote first
	vote := &models.MessageVote{
		MessageID: messageID,
		UserID:    userID,
		Vote:      "down",
	}
	store.Upsert(context.Background(), vote)

	req := httptest.NewRequest(http.MethodGet, "/conversations/"+conversationID.String()+"/messages/"+messageID.String()+"/vote", nil)
	ctx := auth.WithUser(context.Background(), &models.User{ID: userID})

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", conversationID.String())
	rctx.URLParams.Add("messageId", messageID.String())
	req = req.WithContext(context.WithValue(ctx, chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	handler.HandleGetVote(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)

	var resp struct {
		Vote *models.MessageVote `json:"vote"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, "down", resp.Vote.Vote)
}

func TestHandler_RemoveVote(t *testing.T) {
	store := &mockVoteStore{}
	handler := NewHandler(store).WithChecker(allowChecker()).WithMessageStore(&mockMessageStore{belongs: true})

	conversationID := uuid.New()
	messageID := uuid.New()
	userID := uuid.New()

	// Create a vote first
	vote := &models.MessageVote{
		MessageID: messageID,
		UserID:    userID,
		Vote:      "up",
	}
	store.Upsert(context.Background(), vote)

	req := httptest.NewRequest(http.MethodDelete, "/conversations/"+conversationID.String()+"/messages/"+messageID.String()+"/vote", nil)
	ctx := auth.WithUser(context.Background(), &models.User{ID: userID})

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", conversationID.String())
	rctx.URLParams.Add("messageId", messageID.String())
	req = req.WithContext(context.WithValue(ctx, chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	handler.HandleRemoveVote(rr, req)

	assert.Equal(t, http.StatusNoContent, rr.Code)
}

type mockFlagStore struct {
	flags map[uuid.UUID]*models.MessageFlag
}

func (m *mockFlagStore) Create(ctx context.Context, flag *models.MessageFlag) error {
	if m.flags == nil {
		m.flags = make(map[uuid.UUID]*models.MessageFlag)
	}
	flag.ID = uuid.New()
	m.flags[flag.ID] = flag
	return nil
}

func (m *mockFlagStore) ListByStatus(ctx context.Context, status string, limit, offset int) ([]*models.FlagWithContext, error) {
	return nil, nil
}

func (m *mockFlagStore) Resolve(ctx context.Context, id uuid.UUID, status string, resolvedBy *uuid.UUID, note *string) error {
	if flag, ok := m.flags[id]; ok {
		flag.Status = status
		flag.ResolvedBy = resolvedBy
		flag.ResolvedNote = note
	}
	return nil
}

func TestHandler_FlagMessage(t *testing.T) {
	flagStore := &mockFlagStore{}
	handler := NewHandler(nil).WithFlagStore(flagStore).WithChecker(allowChecker()).WithMessageStore(&mockMessageStore{belongs: true})

	conversationID := uuid.New()
	messageID := uuid.New()
	reason := "Inappropriate content"

	reqBody := FlagMessageRequest{
		Reason: &reason,
	}
	body, _ := json.Marshal(reqBody)

	req := httptest.NewRequest(http.MethodPost, "/conversations/"+conversationID.String()+"/messages/"+messageID.String()+"/flag", bytes.NewReader(body))
	req = req.WithContext(authContext())

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", conversationID.String())
	rctx.URLParams.Add("messageId", messageID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	handler.HandleFlagMessage(rr, req)

	assert.Equal(t, http.StatusCreated, rr.Code)
}

func adminContext() context.Context {
	return auth.WithUser(context.Background(), &models.User{
		ID:     uuid.New(),
		Email:  "admin@example.com",
		Groups: []string{"platform-admins"},
	})
}

func TestHandler_ListFlags(t *testing.T) {
	flagStore := &mockFlagStore{}
	handler := NewHandler(nil).WithFlagStore(flagStore)

	req := httptest.NewRequest(http.MethodGet, "/admin/moderation?status=pending", nil)
	req = req.WithContext(adminContext())

	rr := httptest.NewRecorder()
	handler.HandleListFlags(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestHandler_ResolveFlag(t *testing.T) {
	flagStore := &mockFlagStore{
		flags: make(map[uuid.UUID]*models.MessageFlag),
	}
	flagID := uuid.New()
	flagStore.flags[flagID] = &models.MessageFlag{
		ID:     flagID,
		Status: "pending",
	}

	handler := NewHandler(nil).WithFlagStore(flagStore)

	note := "False alarm"
	reqBody := ResolveFlagRequest{
		Status: "dismissed",
		Note:   &note,
	}
	body, _ := json.Marshal(reqBody)

	req := httptest.NewRequest(http.MethodPatch, "/admin/moderation/"+flagID.String(), bytes.NewReader(body))
	req = req.WithContext(adminContext())

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", flagID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	handler.HandleResolveFlag(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, "dismissed", flagStore.flags[flagID].Status)
}

// --- TM-024: vote/flag routes deny callers who cannot view the conversation ---

// voteFlagReq builds a request carrying the conversation {id} and {messageId}
// URL params plus an authenticated user, for the TM-024 gate tests.
func voteFlagReq(method string, body []byte) *http.Request {
	convID := uuid.New()
	msgID := uuid.New()
	var r *http.Request
	if body != nil {
		r = httptest.NewRequest(method, "/conversations/"+convID.String()+"/messages/"+msgID.String()+"/vote", bytes.NewReader(body))
	} else {
		r = httptest.NewRequest(method, "/conversations/"+convID.String()+"/messages/"+msgID.String()+"/vote", nil)
	}
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", convID.String())
	rctx.URLParams.Add("messageId", msgID.String())
	return r.WithContext(context.WithValue(authContext(), chi.RouteCtxKey, rctx))
}

func TestHandler_CastVote_ForbiddenWithoutConversationView(t *testing.T) {
	handler := NewHandler(&mockVoteStore{}).WithChecker(denyChecker())
	body, _ := json.Marshal(CastVoteRequest{Vote: "up"})
	rr := httptest.NewRecorder()
	handler.HandleCastVote(rr, voteFlagReq(http.MethodPost, body))
	assert.Equal(t, http.StatusForbidden, rr.Code)
}

func TestHandler_GetVote_ForbiddenWithoutConversationView(t *testing.T) {
	handler := NewHandler(&mockVoteStore{}).WithChecker(denyChecker())
	rr := httptest.NewRecorder()
	handler.HandleGetVote(rr, voteFlagReq(http.MethodGet, nil))
	assert.Equal(t, http.StatusForbidden, rr.Code)
}

func TestHandler_RemoveVote_ForbiddenWithoutConversationView(t *testing.T) {
	handler := NewHandler(&mockVoteStore{}).WithChecker(denyChecker())
	rr := httptest.NewRecorder()
	handler.HandleRemoveVote(rr, voteFlagReq(http.MethodDelete, nil))
	assert.Equal(t, http.StatusForbidden, rr.Code)
}

func TestHandler_FlagMessage_ForbiddenWithoutConversationView(t *testing.T) {
	handler := NewHandler(nil).WithFlagStore(&mockFlagStore{}).WithChecker(denyChecker())
	body, _ := json.Marshal(FlagMessageRequest{})
	rr := httptest.NewRecorder()
	handler.HandleFlagMessage(rr, voteFlagReq(http.MethodPost, body))
	assert.Equal(t, http.StatusForbidden, rr.Code)
}

func TestHandler_CastVote_RejectsMessageFromOtherConversation(t *testing.T) {
	store := &mockVoteStore{}
	h := NewHandler(store).WithChecker(allowChecker()).WithMessageStore(&mockMessageStore{belongs: false})

	convID, msgID := uuid.New(), uuid.New()
	body, _ := json.Marshal(CastVoteRequest{Vote: "up"})
	req := httptest.NewRequest(http.MethodPost, "/conversations/"+convID.String()+"/messages/"+msgID.String()+"/vote", bytes.NewReader(body))
	req = req.WithContext(authContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", convID.String())
	rctx.URLParams.Add("messageId", msgID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	h.HandleCastVote(rr, req)
	assert.Equal(t, http.StatusNotFound, rr.Code)
	assert.Empty(t, store.votes)
}
