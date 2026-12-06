package sharing

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	appAudit "github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// ShareStore defines the methods needed by the handler
type ShareStore interface {
	Create(ctx context.Context, link *models.SharedLink) error
	GetByToken(ctx context.Context, token string) (*models.SharedLink, error)
	GetByID(ctx context.Context, id uuid.UUID) (*models.SharedLink, error)
	ListByConversation(ctx context.Context, conversationID uuid.UUID) ([]*models.SharedLink, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// ConversationStore defines conversation retrieval methods
type ConversationStore interface {
	GetByID(ctx context.Context, id uuid.UUID) (*models.Conversation, error)
}

// MessageStore defines message retrieval methods
type MessageStore interface {
	ListByConversation(ctx context.Context, conversationID uuid.UUID, cursor *uuid.UUID, limit int) ([]*models.Message, error)
}

// Handler handles sharing endpoints
type Handler struct {
	store     ShareStore
	checker   rebac.Checker
	convStore ConversationStore
	msgStore  MessageStore
}

// NewHandler creates a new sharing handler
func NewHandler(store ShareStore, checker rebac.Checker) *Handler {
	return &Handler{store: store, checker: checker}
}

// WithStores sets conversation and message stores for public view handler
func (h *Handler) WithStores(convStore ConversationStore, msgStore MessageStore) *Handler {
	h.convStore = convStore
	h.msgStore = msgStore
	return h
}

// sharedConversationView is the API-safe projection of a conversation for share
// links. It deliberately omits system_prompt, metadata, owner_id, and
// workspace_id: those are not needed to render a shared conversation and expose
// internal prompts and tenant identifiers to link holders.
type sharedConversationView struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	ModelID   string    `json:"model_id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func newSharedConversationView(conv *models.Conversation) sharedConversationView {
	return sharedConversationView{
		ID:        conv.ID,
		Title:     conv.Title,
		ModelID:   conv.ModelID,
		CreatedAt: conv.CreatedAt,
		UpdatedAt: conv.UpdatedAt,
	}
}

// filterSharedMessages applies a message-scoped share. A link created for one
// message must not expose the rest of the conversation.
func filterSharedMessages(messages []*models.Message, messageID *uuid.UUID) []*models.Message {
	if messageID == nil {
		return messages
	}
	for _, msg := range messages {
		if msg.ID == *messageID && msg.DeletedAt == nil {
			return []*models.Message{msg}
		}
	}
	return nil
}

// CreateShareRequest is the request body for creating a share link
type CreateShareRequest struct {
	MessageID  *string `json:"message_id,omitempty"`
	Visibility string  `json:"visibility"`
	ExpiresAt  *string `json:"expires_at,omitempty"`
}

// HandleCreateShare creates a new share link for a conversation
func (h *Handler) HandleCreateShare(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	conversationID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
		return
	}

	// Check permission - user must have editor or owner access
	allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
		ResourceType: "conversation",
		ResourceID:   conversationID.String(),
		Permission:   "edit",
		SubjectType:  "user",
		SubjectID:    user.ID.String(),
	})
	if err != nil || !allowed {
		api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "not authorized to share this conversation")
		return
	}

	var req CreateShareRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Default to public visibility
	if req.Visibility == "" {
		req.Visibility = "public"
	}

	// Validate visibility
	if req.Visibility != "public" && req.Visibility != "authenticated" {
		api.WriteError(w, http.StatusBadRequest, "INVALID_VISIBILITY", "visibility must be 'public' or 'authenticated'")
		return
	}

	// Generate token
	token, err := GenerateToken()
	if err != nil {
		slog.Error("token generation failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to generate token")
		return
	}

	link := &models.SharedLink{
		ConversationID: conversationID,
		CreatedBy:      user.ID,
		Token:          token,
		Visibility:     req.Visibility,
	}

	// Parse message ID if provided
	if req.MessageID != nil {
		msgID, err := uuid.Parse(*req.MessageID)
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, "INVALID_MESSAGE_ID", "invalid message ID")
			return
		}
		link.MessageID = &msgID
	}

	// Parse expires_at if provided
	if req.ExpiresAt != nil && *req.ExpiresAt != "" {
		expiry, err := time.Parse(time.RFC3339, *req.ExpiresAt)
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, "INVALID_EXPIRY", "expires_at must be ISO 8601 format")
			return
		}
		if expiry.Before(time.Now()) {
			api.WriteError(w, http.StatusBadRequest, "INVALID_EXPIRY", "expires_at must be in the future")
			return
		}
		link.ExpiresAt = &expiry
	}

	if err := h.store.Create(r.Context(), link); err != nil {
		slog.Error("create share link failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create share link")
		return
	}

	// Audit share-link creation with its visibility (TM-017).
	actorType, actorID := auth.ActorInfo(r.Context())
	appAudit.LogEventWithDetail(r.Context(), actorID, actorType, "share.create", "conversation", conversationID.String(), map[string]any{
		"share_id":   link.ID.String(),
		"visibility": link.Visibility,
	})

	api.WriteJSON(w, http.StatusCreated, map[string]interface{}{"link": link})
}

// HandleListShares lists all share links for a conversation
func (h *Handler) HandleListShares(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	conversationID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
		return
	}

	// Check permission
	allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
		ResourceType: "conversation",
		ResourceID:   conversationID.String(),
		Permission:   "view",
		SubjectType:  "user",
		SubjectID:    user.ID.String(),
	})
	if err != nil || !allowed {
		api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "not authorized to view this conversation")
		return
	}

	links, err := h.store.ListByConversation(r.Context(), conversationID)
	if err != nil {
		slog.Error("list shares failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list shares")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"links": links})
}

// HandleRevokeShare deletes a share link
func (h *Handler) HandleRevokeShare(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	linkID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid share link ID")
		return
	}

	// Verify user owns the link or has permission to delete
	link, err := h.store.GetByID(r.Context(), linkID)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "share link not found")
		return
	}

	// User must be the creator OR have edit permission on the conversation
	if link.CreatedBy != user.ID {
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "conversation",
			ResourceID:   link.ConversationID.String(),
			Permission:   "edit",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "not authorized to revoke this share link")
			return
		}
	}

	if err := h.store.Delete(r.Context(), linkID); err != nil {
		slog.Error("revoke share failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to revoke share link")
		return
	}

	// Audit share-link revocation (TM-017).
	actorType, actorID := auth.ActorInfo(r.Context())
	appAudit.LogEventWithDetail(r.Context(), actorID, actorType, "share.revoke", "conversation", link.ConversationID.String(), map[string]any{
		"share_id": linkID.String(),
	})

	w.WriteHeader(http.StatusNoContent)
}

// HandlePublicView serves a shared conversation for unauthenticated access
func (h *Handler) HandlePublicView(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	if token == "" {
		api.WriteError(w, http.StatusBadRequest, "INVALID_TOKEN", "token required")
		return
	}

	// Look up share link
	link, err := h.store.GetByToken(r.Context(), token)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "shared link not found or expired")
		return
	}

	// Public endpoint only serves public visibility links
	if link.Visibility != "public" {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "shared link not found or expired")
		return
	}

	// Fetch conversation
	conv, err := h.convStore.GetByID(r.Context(), link.ConversationID)
	if err != nil {
		slog.Error("fetch conversation failed", "error", err)
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
	}

	// Fetch messages (filter out deleted)
	messages, err := h.msgStore.ListByConversation(r.Context(), link.ConversationID, nil, 1000)
	if err != nil {
		slog.Error("fetch messages failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to fetch messages")
		return
	}

	// Filter deleted messages
	var activeMessages []*models.Message
	for _, msg := range messages {
		if msg.DeletedAt == nil {
			activeMessages = append(activeMessages, msg)
		}
	}

	activeMessages = filterSharedMessages(activeMessages, link.MessageID)
	api.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"conversation": newSharedConversationView(conv),
		"messages":     activeMessages,
	})
}

// HandleAuthenticatedView serves a shared conversation for authenticated access
func (h *Handler) HandleAuthenticatedView(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	if token == "" {
		api.WriteError(w, http.StatusBadRequest, "INVALID_TOKEN", "token required")
		return
	}

	// Look up share link
	link, err := h.store.GetByToken(r.Context(), token)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "shared link not found or expired")
		return
	}

	// Only serve links explicitly shared for viewing (authenticated or the
	// strictly-more-permissive public). Any other visibility is not meant to be
	// served here, so treat it as not found rather than disclosing the
	// conversation (TM-014).
	if link.Visibility != "authenticated" && link.Visibility != "public" {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "shared link not found or expired")
		return
	}

	// Fetch conversation
	conv, err := h.convStore.GetByID(r.Context(), link.ConversationID)
	if err != nil {
		slog.Error("fetch conversation failed", "error", err)
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
	}

	// Fetch messages
	messages, err := h.msgStore.ListByConversation(r.Context(), link.ConversationID, nil, 1000)
	if err != nil {
		slog.Error("fetch messages failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to fetch messages")
		return
	}

	// Filter deleted messages
	var activeMessages []*models.Message
	for _, msg := range messages {
		if msg.DeletedAt == nil {
			activeMessages = append(activeMessages, msg)
		}
	}

	activeMessages = filterSharedMessages(activeMessages, link.MessageID)
	api.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"conversation": newSharedConversationView(conv),
		"messages":     activeMessages,
	})
}

// HandleExport exports a conversation in the requested format
func (h *Handler) HandleExport(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	conversationID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
		return
	}

	// Authorization: caller must be able to view this conversation (mirrors
	// HandleListShares). Without this check, export is a cross-tenant IDOR.
	allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
		ResourceType: "conversation",
		ResourceID:   conversationID.String(),
		Permission:   "view",
		SubjectType:  "user",
		SubjectID:    user.ID.String(),
	})
	if err != nil || !allowed {
		api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "not authorized to view this conversation")
		return
	}

	format := r.URL.Query().Get("format")
	if format == "" {
		format = "markdown"
	}

	// Fetch conversation
	conv, err := h.convStore.GetByID(r.Context(), conversationID)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
	}

	// Fetch messages
	messages, err := h.msgStore.ListByConversation(r.Context(), conversationID, nil, 1000)
	if err != nil {
		slog.Error("fetch messages failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to fetch messages")
		return
	}

	// Filter deleted messages
	var activeMessages []*models.Message
	for _, msg := range messages {
		if msg.DeletedAt == nil {
			activeMessages = append(activeMessages, msg)
		}
	}

	// Export based on format
	var output []byte
	var contentType string
	var filename string

	switch format {
	case "markdown":
		content, err := ExportMarkdown(conv, activeMessages)
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to generate markdown")
			return
		}
		output = []byte(content)
		contentType = "text/markdown"
		filename = fmt.Sprintf("conversation-%s.md", conv.Title)

	case "json":
		content, err := ExportJSON(conv, activeMessages)
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to generate JSON")
			return
		}
		output = []byte(content)
		contentType = "application/json"
		filename = fmt.Sprintf("conversation-%s.json", conv.Title)

	case "pdf":
		content, err := ExportPDF(conv, activeMessages)
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to generate PDF")
			return
		}
		output = content
		contentType = "application/pdf"
		filename = fmt.Sprintf("conversation-%s.pdf", conv.Title)

	default:
		api.WriteError(w, http.StatusBadRequest, "INVALID_FORMAT", "format must be 'markdown', 'json', or 'pdf'")
		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Write(output)
}

// RegisterRoutes mounts sharing routes on the given router
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.With(auth.RequireScope("chat:write")).Post("/conversations/{id}/share", h.HandleCreateShare)
	r.With(auth.RequireScope("chat:read")).Get("/conversations/{id}/shares", h.HandleListShares)
	r.With(auth.RequireScope("chat:write")).Delete("/shares/{id}", h.HandleRevokeShare)
	r.With(auth.RequireScope("chat:read")).Get("/conversations/{id}/export", h.HandleExport)
}

// RegisterPublicRoutes mounts public sharing routes (unauthenticated)
func (h *Handler) RegisterPublicRoutes(r chi.Router) {
	r.Get("/conversations/{token}", h.HandlePublicView)
}

// RegisterAuthenticatedShareRoutes mounts authenticated sharing routes
func (h *Handler) RegisterAuthenticatedShareRoutes(r chi.Router) {
	r.Get("/shared/{token}", h.HandleAuthenticatedView)
}
