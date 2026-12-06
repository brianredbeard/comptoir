package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// moveChecker allows conversation:manage and workspace:view, and records writes.
type moveChecker struct {
	allowWorkspace bool
	updates        []rebac.RelationshipUpdate
}

func (m *moveChecker) Check(_ context.Context, req rebac.CheckRequest) (bool, error) {
	switch req.ResourceType {
	case "conversation":
		return req.Permission == "manage", nil
	case "workspace":
		return m.allowWorkspace, nil
	default:
		return false, nil
	}
}
func (m *moveChecker) CheckBulk(context.Context, []rebac.CheckRequest) ([]bool, error) {
	return nil, nil
}
func (m *moveChecker) LookupResources(context.Context, rebac.LookupRequest) (*rebac.LookupResult, error) {
	return &rebac.LookupResult{}, nil
}
func (m *moveChecker) LookupSubjects(context.Context, rebac.LookupRequest) ([]string, error) {
	return nil, nil
}
func (m *moveChecker) WriteRelationships(_ context.Context, u []rebac.RelationshipUpdate) error {
	m.updates = append(m.updates, u...)
	return nil
}
func (m *moveChecker) ReadRelationships(context.Context, rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

func TestHandleMoveToWorkspace_RequiresTargetAccessAndRevokesOld(t *testing.T) {
	convID, oldWS, newWS := uuid.New(), uuid.New(), uuid.New()
	user := &models.User{ID: uuid.New(), Email: "u@example.com"}

	move := func(checker *moveChecker) *httptest.ResponseRecorder {
		store := &mockConvStore{convs: map[uuid.UUID]*models.Conversation{
			convID: {ID: convID, OwnerID: user.ID, WorkspaceID: &oldWS},
		}}
		h := NewHandler(store, nil, checker, nil)
		body, _ := json.Marshal(MoveToWorkspaceRequest{WorkspaceID: newWS.String()})
		req := withChiParams(httptest.NewRequest(http.MethodPost, "/conversations/"+convID.String()+"/workspace", bytes.NewReader(body)), map[string]string{"id": convID.String()})
		req = req.WithContext(auth.WithUser(req.Context(), user))
		w := httptest.NewRecorder()
		h.HandleMoveToWorkspace(w, req)
		return w
	}

	t.Run("denies a workspace the caller cannot view", func(t *testing.T) {
		checker := &moveChecker{allowWorkspace: false}
		w := move(checker)
		assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
		assert.Empty(t, checker.updates)
	})

	t.Run("moves and deletes the old workspace relation", func(t *testing.T) {
		checker := &moveChecker{allowWorkspace: true}
		w := move(checker)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Len(t, checker.updates, 2)
		assert.Equal(t, rebac.RelationshipCreate, checker.updates[0].Operation)
		assert.Equal(t, newWS.String(), checker.updates[0].SubjectID)
		assert.Equal(t, rebac.RelationshipDelete, checker.updates[1].Operation)
		assert.Equal(t, oldWS.String(), checker.updates[1].SubjectID)
	})
}

func TestHandleCreate_RejectsForeignWorkspace(t *testing.T) {
	wsID := uuid.New()
	store := &mockConvStore{}
	h := NewHandler(store, nil, &mockCheckerChat{allowed: false}, nil)
	body, _ := json.Marshal(CreateConversationRequest{Title: "x", ModelID: "openai/gpt-4", WorkspaceID: strPtr(wsID.String())})
	req := httptest.NewRequest(http.MethodPost, "/conversations", bytes.NewReader(body))
	req = req.WithContext(chatUserCtx())
	w := httptest.NewRecorder()
	h.HandleCreate(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
}

func strPtr(s string) *string { return &s }

func TestCanUseWorkspaceDocuments(t *testing.T) {
	wsID, userID := uuid.New(), uuid.New()
	h := NewMessageHandler(&mockMsgStore{}, &mockConvStore{}, nil, &mockCheckerChat{allowed: false}, nil, nil)
	assert.False(t, h.canUseWorkspaceDocuments(context.Background(), userID, wsID), "denied workspace must not retrieve documents")

	h = NewMessageHandler(&mockMsgStore{}, &mockConvStore{}, nil, &mockCheckerChat{allowed: true}, nil, nil)
	assert.True(t, h.canUseWorkspaceDocuments(context.Background(), userID, wsID), "authorized workspace may retrieve documents")
}

type recordingGuardrail struct {
	texts []string
	err   error
}

func (g *recordingGuardrail) EvaluateChat(_ context.Context, _ uuid.UUID, texts []string, _ *int) error {
	g.texts = append(g.texts, texts...)
	return g.err
}

func TestEvaluateGuardrails_ScansAllRolesAndParts(t *testing.T) {
	wsID := uuid.New()
	g := &recordingGuardrail{}
	h := NewMessageHandler(&mockMsgStore{}, &mockConvStore{}, nil, &mockCheckerChat{allowed: true}, nil, nil).
		WithGuardrailEvaluator(g)
	msgs := []providers.Message{
		{Role: "system", Content: "system rule"},
		{Role: "user", Content: "user text"},
		{Role: "assistant", Content: []providers.ContentPart{{Type: "text", Text: "history text"}}},
	}
	err := h.evaluateGuardrails(context.Background(), &models.Conversation{WorkspaceID: &wsID}, msgs)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"system rule", "user text", "history text"}, g.texts)
}
