package documents

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

type Handler struct {
	store   *Store
	checker rebac.Checker
}

func NewHandler(store *Store, checker rebac.Checker) *Handler {
	return &Handler{store: store, checker: checker}
}

func (h *Handler) HandleUpload(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	r.ParseMultipartForm(32 << 20) // 32MB max

	wsID := r.FormValue("workspace_id")
	if wsID == "" {
		api.WriteError(w, http.StatusBadRequest, "MISSING_WORKSPACE", "workspace_id is required")
		return
	}

	workspaceID, err := uuid.Parse(wsID)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid workspace_id")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "MISSING_FILE", "file is required")
		return
	}
	defer file.Close()

	doc := &models.Document{
		WorkspaceID: workspaceID,
		Filename:    header.Filename,
		MimeType:    header.Header.Get("Content-Type"),
		SizeBytes:   header.Size,
		Status:      "pending",
		UploadedBy:  &user.ID,
	}

	if err := h.store.Create(r.Context(), doc); err != nil {
		slog.Error("create document failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create document")
		return
	}

	// Write ReBAC relationship
	if h.checker != nil {
		h.checker.WriteRelationships(r.Context(), []rebac.RelationshipUpdate{
			{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "document",
				ResourceID:   doc.ID.String(),
				Relation:     "owner",
				SubjectType:  "user",
				SubjectID:    user.ID.String(),
			},
		})
	}

	// TODO: trigger async ingest via sidecar gRPC call

	api.WriteJSON(w, http.StatusCreated, doc)
}

func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid document ID")
		return
	}

	doc, err := h.store.GetByID(r.Context(), id)
	if err != nil || doc == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "document not found")
		return
	}

	api.WriteJSON(w, http.StatusOK, doc)
}

func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	wsID := r.URL.Query().Get("workspace_id")
	if wsID == "" {
		api.WriteError(w, http.StatusBadRequest, "MISSING_WORKSPACE", "workspace_id query param required")
		return
	}

	workspaceID, err := uuid.Parse(wsID)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid workspace_id")
		return
	}

	docs, err := h.store.ListByWorkspace(r.Context(), workspaceID)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list documents")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"documents": docs})
}

func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid document ID")
		return
	}

	if err := h.store.Delete(r.Context(), id); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete document")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Post("/documents", h.HandleUpload)
	r.Get("/documents", h.HandleList)
	r.Get("/documents/{id}", h.HandleGet)
	r.Delete("/documents/{id}", h.HandleDelete)
}
