package documents

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/authz"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// StoreInterface defines document store methods
type StoreInterface interface {
	Create(ctx context.Context, doc *models.Document) error
	GetByID(ctx context.Context, id uuid.UUID) (*models.Document, error)
	ListByWorkspace(ctx context.Context, wsID uuid.UUID) ([]*models.Document, error)
	UpdateStatus(ctx context.Context, id uuid.UUID, status string, chunkCount int) error
	Delete(ctx context.Context, id uuid.UUID) error
}

// RAGClientInterface defines RAG operations
type RAGClientInterface interface {
	IngestDocument(ctx context.Context, docID, filename string, content []byte, mimeType string) (int32, error)
}

// maxUploadBytes bounds the total document upload request body.
const maxUploadBytes = 32 << 20 // 32 MiB

type Handler struct {
	store     StoreInterface
	checker   rebac.Checker
	ragClient RAGClientInterface
}

func NewHandler(store StoreInterface, checker rebac.Checker, ragClient RAGClientInterface) *Handler {
	return &Handler{store: store, checker: checker, ragClient: ragClient}
}

func (h *Handler) HandleUpload(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}
	user := auth.UserFromContext(r.Context()) // may be nil for service accounts

	// Bound the total request body: ParseMultipartForm's argument is only the
	// in-memory threshold (larger parts spill to disk), so without this a huge
	// upload exhausts disk/memory.
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			api.WriteError(w, http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", "upload exceeds maximum allowed size")
		} else {
			api.WriteError(w, http.StatusBadRequest, "INVALID_UPLOAD", "invalid multipart form")
		}
		return
	}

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

	// Check user has use_documents permission on the workspace
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType:  "workspace",
			ResourceID:    workspaceID.String(),
			Permission:    "use_documents",
			RequiredScope: "documents:write",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "MISSING_FILE", "file is required")
		return
	}
	defer file.Close()

	// Read file content
	content, err := io.ReadAll(file)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "READ_ERROR", "failed to read file")
		return
	}

	mimeType := header.Header.Get("Content-Type")

	// Validate image dimensions for image uploads (TM-023)
	if err := validateDocumentImageDimensions(content, mimeType); err != nil {
		slog.Warn("document image dimension validation failed", "filename", header.Filename, "error", err)
		api.WriteError(w, http.StatusBadRequest, "IMAGE_INVALID", "image dimensions exceed allowed limits")
		return
	}

	// UploadedBy is nil for service accounts (no local user row)
	doc := &models.Document{
		WorkspaceID: workspaceID,
		Filename:    header.Filename,
		MimeType:    mimeType,
		SizeBytes:   header.Size,
		Status:      "pending",
	}
	if user != nil {
		doc.UploadedBy = &user.ID
	}

	if err := h.store.Create(r.Context(), doc); err != nil {
		slog.Error("create document failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create document")
		return
	}

	// Write ReBAC relationship - derive subject from principal
	if h.checker != nil {
		subjectType := string(principal.PrincipalType)
		subjectID := principal.PrincipalID
		if principal.PrincipalType == auth.PrincipalUser && principal.UserID != nil {
			subjectID = principal.UserID.String()
		} else if principal.PrincipalType == auth.PrincipalServiceAccount && principal.KeycloakClientID != nil {
			subjectID = *principal.KeycloakClientID
		}

		h.checker.WriteRelationships(r.Context(), []rebac.RelationshipUpdate{
			{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "document",
				ResourceID:   doc.ID.String(),
				Relation:     "owner",
				SubjectType:  subjectType,
				SubjectID:    subjectID,
			},
		})
	}

	// Audit with principal metadata
	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "document.upload", "document", doc.ID.String())

	// Trigger async ingest via sidecar gRPC
	// Use detached context — ingest runs in background after HTTP response is sent.
	// r.Context() is cancelled when the response completes, which would abort the gRPC call.
	if h.ragClient != nil {
		go func() {
			ctx := context.Background()
			h.store.UpdateStatus(ctx, doc.ID, "processing", 0)
			chunkCount, err := h.ragClient.IngestDocument(ctx, doc.ID.String(), doc.Filename, content, doc.MimeType)
			if err != nil {
				slog.Error("document ingest failed", "doc_id", doc.ID, "error", err)
				h.store.UpdateStatus(ctx, doc.ID, "error", 0)
				return
			}
			h.store.UpdateStatus(ctx, doc.ID, "ready", int(chunkCount))
			slog.Info("document ingested", "doc_id", doc.ID, "chunks", chunkCount)
		}()
	}

	api.WriteJSON(w, http.StatusCreated, doc)
}

func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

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

	// Check user has view permission on the document's workspace
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType:  "workspace",
			ResourceID:    doc.WorkspaceID.String(),
			Permission:    "view",
			RequiredScope: "documents:read",
		}); err != nil {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "document not found")
			return
		}
	}

	api.WriteJSON(w, http.StatusOK, doc)
}

func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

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

	// Check user has view permission on the workspace
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType:  "workspace",
			ResourceID:    workspaceID.String(),
			Permission:    "view",
			RequiredScope: "documents:read",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}
	}

	docs, err := h.store.ListByWorkspace(r.Context(), workspaceID)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list documents")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"documents": docs})
}

func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid document ID")
		return
	}

	// Fetch the document to get its workspace for permission check
	doc, err := h.store.GetByID(r.Context(), id)
	if err != nil || doc == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "document not found")
		return
	}

	// Check user has edit permission on the document's workspace
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType:  "workspace",
			ResourceID:    doc.WorkspaceID.String(),
			Permission:    "edit",
			RequiredScope: "documents:write",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}
	}

	if err := h.store.Delete(r.Context(), id); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete document")
		return
	}

	// Audit with principal metadata
	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "document.delete", "document", id.String())
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Post("/documents", h.HandleUpload)
	r.Get("/documents", h.HandleList)
	r.Get("/documents/{id}", h.HandleGet)
	r.Delete("/documents/{id}", h.HandleDelete)
}
