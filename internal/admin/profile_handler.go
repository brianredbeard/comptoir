package admin

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/api"
)

// ProfileStore defines methods for user profile updates
type ProfileStore interface {
	UpdateUserProfile(ctx context.Context, userID uuid.UUID, defaultCostCenter string) error
}

// ProfileHandler handles user profile endpoints
type ProfileHandler struct {
	store ProfileStore
}

// NewProfileHandler creates a new profile handler
func NewProfileHandler(store ProfileStore) *ProfileHandler {
	return &ProfileHandler{store: store}
}

// HandleUpdateProfile handles PATCH /users/me
func (h *ProfileHandler) HandleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	var req struct {
		DefaultCostCenter string `json:"default_cost_center"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	if err := h.store.UpdateUserProfile(r.Context(), user.ID, req.DefaultCostCenter); err != nil {
		slog.Error("update user profile failed", "error", err, "user_id", user.ID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to update profile")
		return
	}

	audit.LogEventWithDetail(r.Context(), user.ID.String(), "user", "user.profile.update_cost_center", "user", user.ID.String(), map[string]any{
		"default_cost_center": req.DefaultCostCenter,
	})

	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// RegisterRoutes mounts profile routes
func (h *ProfileHandler) RegisterRoutes(r chi.Router) {
	r.Patch("/users/me", h.HandleUpdateProfile)
	r.With(AdminOnly).Put("/admin/users/{userId}/profile", h.HandleAdminUpdateProfile)
}

// HandleAdminUpdateProfile handles PUT /admin/users/{id}/profile for admin overrides
func (h *ProfileHandler) HandleAdminUpdateProfile(w http.ResponseWriter, r *http.Request) {
	userID, err := uuid.Parse(chi.URLParam(r, "userId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid user ID")
		return
	}

	var req struct {
		DefaultCostCenter string `json:"default_cost_center"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	if err := h.store.UpdateUserProfile(r.Context(), userID, req.DefaultCostCenter); err != nil {
		slog.Error("admin update user profile failed", "error", err, "user_id", userID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to update profile")
		return
	}

	actor := auth.UserFromContext(r.Context())
	if actor != nil {
		audit.LogEventWithDetail(r.Context(), actor.ID.String(), "user", "admin.user.update_cost_center", "user", userID.String(), map[string]any{
			"default_cost_center": req.DefaultCostCenter,
		})
	}

	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

