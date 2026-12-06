package feedback

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// VoteStoreInterface defines vote store methods
type VoteStoreInterface interface {
	Upsert(ctx context.Context, vote *models.MessageVote) error
	GetByMessageAndUser(ctx context.Context, messageID, userID uuid.UUID) (*models.MessageVote, error)
	Delete(ctx context.Context, messageID, userID uuid.UUID) error
}

// FlagStoreInterface defines flag store methods
type FlagStoreInterface interface {
	Create(ctx context.Context, flag *models.MessageFlag) error
	ListByStatus(ctx context.Context, status string, limit, offset int) ([]*models.FlagWithContext, error)
	Resolve(ctx context.Context, id uuid.UUID, status string, resolvedBy *uuid.UUID, note *string) error
}

// Handler handles feedback endpoints
// MessageStoreInterface verifies that a message belongs to the conversation in
// the URL. Votes/flags are sub-resources: conversation view alone must not allow
// writing to an arbitrary message UUID.
type MessageStoreInterface interface {
	BelongsToConversation(ctx context.Context, messageID, conversationID uuid.UUID) (bool, error)
}

type Handler struct {
	voteStore VoteStoreInterface
	flagStore FlagStoreInterface
	checker   rebac.Checker
	messages  MessageStoreInterface
}

// NewHandler creates a new feedback handler
func NewHandler(voteStore VoteStoreInterface) *Handler {
	return &Handler{voteStore: voteStore}
}

// WithFlagStore sets the flag store
func (h *Handler) WithFlagStore(flagStore FlagStoreInterface) *Handler {
	h.flagStore = flagStore
	return h
}

// WithChecker sets the ReBAC checker used to authorize conversation access on
// vote/flag routes (TM-024).
func (h *Handler) WithChecker(checker rebac.Checker) *Handler {
	h.checker = checker
	return h
}

// WithMessageStore enables the message→conversation binding check.
func (h *Handler) WithMessageStore(store MessageStoreInterface) *Handler {
	h.messages = store
	return h
}

// messageInConversation fails closed on lookup errors and on a nil store.
func (h *Handler) messageInConversation(ctx context.Context, convID, msgID uuid.UUID) bool {
	if h.messages == nil {
		return false
	}
	ok, err := h.messages.BelongsToConversation(ctx, msgID, convID)
	return err == nil && ok
}

// canViewConversation reports whether the caller holds "view" on the conversation
// named by the {id} URL param. Vote/flag operate on a message inside a
// conversation, so a caller who cannot view the conversation must not vote on,
// read votes for, or flag its messages (TM-024). Fails closed: a nil checker,
// an invalid id, or a checker error is treated as denial.
func (h *Handler) canViewConversation(r *http.Request, userID uuid.UUID) bool {
	if h.checker == nil {
		return false
	}
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return false
	}
	allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
		ResourceType: "conversation",
		ResourceID:   convID.String(),
		Permission:   "view",
		SubjectType:  "user",
		SubjectID:    userID.String(),
	})
	return err == nil && allowed
}

// CastVoteRequest is the request body for casting a vote
type CastVoteRequest struct {
	Vote     string  `json:"vote"` // 'up' or 'down'
	Category *string `json:"category,omitempty"`
	Feedback *string `json:"feedback,omitempty"`
}

// FlagMessageRequest is the request body for flagging a message
type FlagMessageRequest struct {
	Reason *string `json:"reason,omitempty"`
}

// ResolveFlagRequest is the request body for resolving a flag
type ResolveFlagRequest struct {
	Status string  `json:"status"` // 'dismissed', 'acknowledged', 'escalated'
	Note   *string `json:"note,omitempty"`
}

// HandleCastVote creates or updates a vote on a message
func (h *Handler) HandleCastVote(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	if !h.canViewConversation(r, user.ID) {
		api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
		return
	}

	messageID, err := uuid.Parse(chi.URLParam(r, "messageId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid message ID")
		return
	}
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || !h.messageInConversation(r.Context(), convID, messageID) {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "message not found")
		return
	}

	var req CastVoteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Validate vote
	if req.Vote != "up" && req.Vote != "down" {
		api.WriteError(w, http.StatusBadRequest, "INVALID_VOTE", "vote must be 'up' or 'down'")
		return
	}

	vote := &models.MessageVote{
		MessageID: messageID,
		UserID:    user.ID,
		Vote:      req.Vote,
		Category:  req.Category,
		Feedback:  req.Feedback,
	}

	if err := h.voteStore.Upsert(r.Context(), vote); err != nil {
		slog.Error("cast vote failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to cast vote")
		return
	}

	audit.LogEvent(r.Context(), user.ID.String(), "user", "message.vote", "message", messageID.String())

	api.WriteJSON(w, http.StatusOK, map[string]any{"vote": vote})
}

// HandleGetVote retrieves the user's vote on a message
func (h *Handler) HandleGetVote(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	if !h.canViewConversation(r, user.ID) {
		api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
		return
	}

	messageID, err := uuid.Parse(chi.URLParam(r, "messageId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid message ID")
		return
	}
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || !h.messageInConversation(r.Context(), convID, messageID) {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "message not found")
		return
	}

	vote, err := h.voteStore.GetByMessageAndUser(r.Context(), messageID, user.ID)
	if err != nil {
		slog.Error("get vote failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to get vote")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]any{"vote": vote})
}

// HandleRemoveVote deletes the user's vote on a message
func (h *Handler) HandleRemoveVote(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	if !h.canViewConversation(r, user.ID) {
		api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
		return
	}

	messageID, err := uuid.Parse(chi.URLParam(r, "messageId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid message ID")
		return
	}
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || !h.messageInConversation(r.Context(), convID, messageID) {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "message not found")
		return
	}

	if err := h.voteStore.Delete(r.Context(), messageID, user.ID); err != nil {
		slog.Error("remove vote failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to remove vote")
		return
	}

	audit.LogEvent(r.Context(), user.ID.String(), "user", "message.vote.remove", "message", messageID.String())

	w.WriteHeader(http.StatusNoContent)
}

// HandleFlagMessage creates a moderation flag on a message
func (h *Handler) HandleFlagMessage(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	if !h.canViewConversation(r, user.ID) {
		api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
		return
	}

	messageID, err := uuid.Parse(chi.URLParam(r, "messageId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid message ID")
		return
	}
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || !h.messageInConversation(r.Context(), convID, messageID) {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "message not found")
		return
	}

	var req FlagMessageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	flag := &models.MessageFlag{
		MessageID:  messageID,
		ReporterID: user.ID,
		Reason:     req.Reason,
		Status:     "pending",
	}

	if err := h.flagStore.Create(r.Context(), flag); err != nil {
		slog.Error("flag message failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to flag message")
		return
	}

	audit.LogEvent(r.Context(), user.ID.String(), "user", "message.flag", "message", messageID.String())

	api.WriteJSON(w, http.StatusCreated, map[string]any{"flag": flag})
}

// HandleListFlags returns moderation flags filtered by status
func (h *Handler) HandleListFlags(w http.ResponseWriter, r *http.Request) {
	// Platform-admin gating is enforced by the pre-handler dispatcher
	// (PlatformAdmin policy on /admin/moderation) (TM-027).
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "pending"
	}

	// TODO: Parse limit/offset from query params
	limit := 20
	offset := 0

	flags, err := h.flagStore.ListByStatus(r.Context(), status, limit, offset)
	if err != nil {
		slog.Error("list flags failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list flags")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]any{"flags": flags})
}

// HandleResolveFlag resolves a moderation flag
func (h *Handler) HandleResolveFlag(w http.ResponseWriter, r *http.Request) {
	// Platform-admin gating is enforced by the pre-handler dispatcher
	// (PlatformAdmin policy on /admin/moderation/{id}) (TM-027).
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	flagID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid flag ID")
		return
	}

	var req ResolveFlagRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Validate status
	validStatuses := map[string]bool{"dismissed": true, "acknowledged": true, "escalated": true}
	if !validStatuses[req.Status] {
		api.WriteError(w, http.StatusBadRequest, "INVALID_STATUS", "status must be 'dismissed', 'acknowledged', or 'escalated'")
		return
	}

	if err := h.flagStore.Resolve(r.Context(), flagID, req.Status, &user.ID, req.Note); err != nil {
		slog.Error("resolve flag failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to resolve flag")
		return
	}

	audit.LogEvent(r.Context(), user.ID.String(), "user", "moderation.resolve", "flag", flagID.String())

	api.WriteJSON(w, http.StatusOK, map[string]any{"status": req.Status})
}

// RegisterVoteRoutes mounts vote routes on the given router
func (h *Handler) RegisterVoteRoutes(r chi.Router) {
	r.Post("/conversations/{id}/messages/{messageId}/vote", h.HandleCastVote)
	r.Get("/conversations/{id}/messages/{messageId}/vote", h.HandleGetVote)
	r.Delete("/conversations/{id}/messages/{messageId}/vote", h.HandleRemoveVote)
	r.Post("/conversations/{id}/messages/{messageId}/flag", h.HandleFlagMessage)
}

// RegisterAdminRoutes mounts admin moderation routes
func (h *Handler) RegisterAdminRoutes(r chi.Router) {
	r.Get("/admin/moderation", h.HandleListFlags)
	r.Patch("/admin/moderation/{id}", h.HandleResolveFlag)
}
