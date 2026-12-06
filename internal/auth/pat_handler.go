package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redhat/chatplatform/pkg/api"
)

// PATStoreInterface defines PAT store methods
type PATStoreInterface interface {
	Create(ctx context.Context, userID uuid.UUID, name string, scopes []string, expiresAt *time.Time) (*PATWithToken, error)
	ListByUser(ctx context.Context, userID uuid.UUID) ([]*PAT, error)
	Delete(ctx context.Context, id, userID uuid.UUID) error
	ValidateToken(ctx context.Context, plaintext string) (uuid.UUID, []string, error)
}

// PATHandler handles PAT management endpoints
type PATHandler struct {
	store PATStoreInterface
}

// NewPATHandler creates a new PAT handler
func NewPATHandler(store PATStoreInterface) *PATHandler {
	return &PATHandler{store: store}
}

// CreatePATRequest is the request body for creating a PAT
type CreatePATRequest struct {
	Name      string   `json:"name"`
	Scopes    []string `json:"scopes"`
	ExpiresIn *int     `json:"expires_in_days,omitempty"` // days until expiry
}

// HandleCreate creates a new PAT
func (h *PATHandler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	user := UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	var req CreatePATRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	if req.Name == "" {
		api.WriteError(w, http.StatusBadRequest, "MISSING_NAME", "token name is required")
		return
	}

	// A token with no scopes has no access (RequireScope now denies scopeless
	// PATs). Reject at creation so callers don't mint useless/ambiguous tokens.
	if len(req.Scopes) == 0 {
		api.WriteError(w, http.StatusBadRequest, "MISSING_SCOPES", "at least one scope is required")
		return
	}
	// Validate against the canonical vocabulary. A PAT may never mint a scope it
	// does not itself hold: otherwise a read-only token can be exchanged for a
	// write-capable one, defeating delegation and leak containment.
	principal := PrincipalFromContext(r.Context())
	for _, scope := range req.Scopes {
		if !KnownScopes[scope] {
			api.WriteError(w, http.StatusBadRequest, "INVALID_SCOPE", "unknown scope: "+scope)
			return
		}
		if principal != nil && principal.AuthMethod == AuthMethodPAT && !scopePresent(principal.Scopes, scope) {
			api.WriteError(w, http.StatusForbidden, "SCOPE_ESCALATION", "cannot mint a scope the credential does not hold: "+scope)
			return
		}
	}

	var expiresAt *time.Time
	if req.ExpiresIn != nil {
		t := time.Now().AddDate(0, 0, *req.ExpiresIn)
		expiresAt = &t
	}

	pat, err := h.store.Create(r.Context(), user.ID, req.Name, req.Scopes, expiresAt)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create token")
		return
	}

	api.WriteJSON(w, http.StatusCreated, pat)
}

// HandleList lists PATs for the authenticated user
func (h *PATHandler) HandleList(w http.ResponseWriter, r *http.Request) {
	user := UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	pats, err := h.store.ListByUser(r.Context(), user.ID)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list tokens")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"tokens": pats})
}

// HandleDelete revokes a PAT
func (h *PATHandler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	user := UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid token ID")
		return
	}

	if err := h.store.Delete(r.Context(), id, user.ID); err != nil {
		if err == pgx.ErrNoRows {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "token not found")
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete token")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// RegisterPATRoutes mounts PAT routes
func (h *PATHandler) RegisterPATRoutes(r chi.Router) {
	r.Post("/auth/tokens", h.HandleCreate)
	r.Get("/auth/tokens", h.HandleList)
	r.Delete("/auth/tokens/{id}", h.HandleDelete)
}
