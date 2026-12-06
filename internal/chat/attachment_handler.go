package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// AttachmentStorer defines the interface for attachment persistence
type AttachmentStorer interface {
	Create(ctx context.Context, att *models.Attachment) error
	GetByID(ctx context.Context, id uuid.UUID) (*models.Attachment, error)
	ListByMessage(ctx context.Context, messageID uuid.UUID) ([]*models.Attachment, error)
	ListPending(ctx context.Context, conversationID uuid.UUID) ([]*models.Attachment, error)
	LinkToMessage(ctx context.Context, attachmentIDs []uuid.UUID, messageID uuid.UUID) error
	UpdateMode(ctx context.Context, id uuid.UUID, mode string) error
	Delete(ctx context.Context, id uuid.UUID) error
}

type AttachmentHandler struct {
	store     AttachmentStorer
	checker   rebac.Checker
	ragClient RAGIngester
	uploadDir string
}

func NewAttachmentHandler(store AttachmentStorer, checker rebac.Checker, uploadDir string) *AttachmentHandler {
	return &AttachmentHandler{
		store:     store,
		checker:   checker,
		uploadDir: uploadDir,
	}
}

// WithRAGClient sets the RAG client for large file ingestion
func (h *AttachmentHandler) WithRAGClient(client RAGIngester) *AttachmentHandler {
	h.ragClient = client
	return h
}

func (h *AttachmentHandler) authorizeConversation(w http.ResponseWriter, r *http.Request, user *models.User, convID uuid.UUID, permission string) bool {
	allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
		ResourceType: "conversation",
		ResourceID:   convID.String(),
		Permission:   permission,
		SubjectType:  "user",
		SubjectID:    user.ID.String(),
	})
	if err != nil || !allowed {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return false
	}
	return true
}

// HandleUpload handles POST /conversations/{id}/attachments
func (h *AttachmentHandler) HandleUpload(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
		return
	}

	// Authorization check — need edit permission to upload attachments
	if !h.authorizeConversation(w, r, user, convID, "edit") {
		return
	}

	// Limit request body to 32MB
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)

	if err := r.ParseMultipartForm(32 << 20); err != nil {
		api.WriteError(w, http.StatusBadRequest, "FILE_TOO_LARGE", "file exceeds 32MB limit")
		return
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

	// Generate unique ID for this upload
	attID := uuid.New()

	// Sanitize filename: strip any directory components to prevent path traversal
	safeFilename := filepath.Base(header.Filename)
	if safeFilename == "." || safeFilename == "/" || safeFilename == string(filepath.Separator) {
		api.WriteError(w, http.StatusBadRequest, "INVALID_FILENAME", "invalid filename")
		return
	}

	// Storage path: <conv_id>/<att_id>/<filename>
	storagePath := filepath.Join(convID.String(), attID.String(), safeFilename)
	fullPath := filepath.Join(h.uploadDir, storagePath)

	// Verify resolved path is within upload directory
	absUploadDir, _ := filepath.Abs(h.uploadDir)
	absFullPath, _ := filepath.Abs(fullPath)
	if !strings.HasPrefix(absFullPath, absUploadDir+string(filepath.Separator)) {
		api.WriteError(w, http.StatusBadRequest, "INVALID_FILENAME", "invalid filename")
		return
	}

	// Create directory
	if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
		slog.Error("create upload directory failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create upload directory")
		return
	}

	// Write file to disk
	if err := os.WriteFile(fullPath, content, 0644); err != nil {
		slog.Error("write file failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to write file")
		return
	}

	// Get MIME type
	mimeType := header.Header.Get("Content-Type")
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	// Detect category and extract content
	category := DetectCategory(mimeType, header.Filename)
	var extractedContent string
	var lang string
	var metadata []byte

	if category == "pdf" {
		// Extract PDF text
		pdfText, pageCount, err := ExtractPDFText(content)
		if err != nil {
			slog.Warn("PDF extraction failed, storing as-is", "error", err)
		}
		if pdfText != "" {
			extractedContent = pdfText
		}
		if pageCount > 0 {
			metadata = []byte(fmt.Sprintf(`{"pages": %d}`, pageCount))
		}
	} else {
		// Extract text/code
		extractedContent, lang = ExtractText(category, header.Filename, content)
		if lang != "" {
			metadata = []byte(fmt.Sprintf(`{"language": "%s"}`, lang))
		}
	}

	// Determine mode based on extracted text size, not raw file size
	mode := DetermineMode(category, extractedContent)

	att := &models.Attachment{
		ConversationID: convID,
		Filename:       safeFilename,
		MimeType:       mimeType,
		SizeBytes:      header.Size,
		StoragePath:    storagePath,
		Category:       category,
		Mode:           mode,
		UploadedBy:     &user.ID,
	}

	if extractedContent != "" {
		att.ExtractedContent = &extractedContent
	}
	if metadata != nil {
		att.Metadata = metadata
	}

	if err := h.store.Create(r.Context(), att); err != nil {
		slog.Error("create attachment record failed", "error", err)
		// Clean up file
		os.Remove(fullPath)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create attachment")
		return
	}

	// If mode is RAG, ingest to sidecar
	if att.Mode == "rag" && h.ragClient != nil {
		docID, chunkCount, err := IngestAttachmentToRAG(r.Context(), h.ragClient, att.ID, att.Filename, content, att.MimeType)
		if err != nil {
			slog.Warn("RAG ingestion failed, falling back to full mode", "error", err)
			// Update mode to full as fallback
			h.store.UpdateMode(r.Context(), att.ID, "full")
			att.Mode = "full"
		} else if docID != "" {
			// Store RAG doc ID in metadata
			metadata := fmt.Sprintf(`{"rag_document_id": "%s", "source": "attachment", "message_id": null, "chunk_count": %d}`, docID, chunkCount)
			att.Metadata = []byte(metadata)
		}
	}

	audit.LogEvent(r.Context(), user.ID.String(), "user", "attachment.upload", "attachment", att.ID.String())

	// Return attachment with URL
	response := struct {
		models.Attachment
		URL string `json:"url"`
	}{
		Attachment: *att,
		URL:        "/api/v1/conversations/" + convID.String() + "/attachments/" + att.ID.String() + "/download",
	}

	api.WriteJSON(w, http.StatusCreated, response)
}

// HandleList returns pending attachments for a conversation
func (h *AttachmentHandler) HandleList(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
		return
	}
	if !h.authorizeConversation(w, r, user, convID, "view") {
		return
	}

	atts, err := h.store.ListPending(r.Context(), convID)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list attachments")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"attachments": atts})
}

// HandleDelete deletes an attachment and its file
func (h *AttachmentHandler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
		return
	}
	if !h.authorizeConversation(w, r, user, convID, "edit") {
		return
	}

	attID, err := uuid.Parse(chi.URLParam(r, "attachmentId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ATTACHMENT_ID", "invalid attachment ID")
		return
	}

	// Get attachment to find storage path
	att, err := h.store.GetByID(r.Context(), attID)
	if err != nil || att == nil || att.ConversationID != convID {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "attachment not found")
		return
	}

	// Delete from database
	if err := h.store.Delete(r.Context(), attID); err != nil {
		slog.Error("delete attachment record failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete attachment")
		return
	}

	// Clean up file from disk — validate path stays within upload directory
	fullPath := filepath.Join(h.uploadDir, att.StoragePath)
	absUploadDir, _ := filepath.Abs(h.uploadDir)
	absFullPath, _ := filepath.Abs(fullPath)
	if strings.HasPrefix(absFullPath, absUploadDir+string(filepath.Separator)) {
		if err := os.Remove(absFullPath); err != nil {
			slog.Warn("failed to remove attachment file", "path", absFullPath, "error", err)
		}
	} else {
		slog.Error("attachment path escapes upload dir, skipping delete", "path", att.StoragePath)
	}

	audit.LogEvent(r.Context(), user.ID.String(), "user", "attachment.delete", "attachment", attID.String())
	w.WriteHeader(http.StatusNoContent)
}

// HandleUpdateMode handles PATCH /conversations/{id}/attachments/{attachmentId}/mode
func (h *AttachmentHandler) HandleUpdateMode(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
		return
	}
	if !h.authorizeConversation(w, r, user, convID, "edit") {
		return
	}

	attID, err := uuid.Parse(chi.URLParam(r, "attachmentId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ATTACHMENT_ID", "invalid attachment ID")
		return
	}

	var req struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	if req.Mode != "full" && req.Mode != "rag" {
		api.WriteError(w, http.StatusBadRequest, "INVALID_MODE", "mode must be 'full' or 'rag'")
		return
	}

	// Get attachment
	att, err := h.store.GetByID(r.Context(), attID)
	if err != nil || att == nil || att.ConversationID != convID {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "attachment not found")
		return
	}

	// Update mode
	if err := h.store.UpdateMode(r.Context(), attID, req.Mode); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to update mode")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// HandleDownload serves an attachment only to users who can view its conversation.
func (h *AttachmentHandler) HandleDownload(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
		return
	}
	if !h.authorizeConversation(w, r, user, convID, "view") {
		return
	}
	attID, err := uuid.Parse(chi.URLParam(r, "attachmentId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ATTACHMENT_ID", "invalid attachment ID")
		return
	}
	att, err := h.store.GetByID(r.Context(), attID)
	if err != nil || att == nil || att.ConversationID != convID {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "attachment not found")
		return
	}
	root, err := filepath.Abs(h.uploadDir)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "invalid upload directory")
		return
	}
	fullPath := filepath.Join(root, att.StoragePath)
	rel, err := filepath.Rel(root, fullPath)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "attachment not found")
		return
	}
	info, err := os.Stat(fullPath)
	if err != nil || !info.Mode().IsRegular() {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "attachment not found")
		return
	}
	mediaType, _, _ := mime.ParseMediaType(att.MimeType)
	switch mediaType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		w.Header().Set("Content-Disposition", "inline")
		w.Header().Set("Content-Type", mediaType)
	default:
		w.Header().Set("Content-Disposition", "attachment")
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeFile(w, r, fullPath)
}

// RegisterAttachmentRoutes mounts attachment routes
func (h *AttachmentHandler) RegisterAttachmentRoutes(r chi.Router) {
	r.With(auth.RequireScope("chat:write")).Post("/conversations/{id}/attachments", h.HandleUpload)
	r.With(auth.RequireScope("chat:read")).Get("/conversations/{id}/attachments", h.HandleList)
	r.With(auth.RequireScope("chat:read")).Get("/conversations/{id}/attachments/{attachmentId}/download", h.HandleDownload)
	r.With(auth.RequireScope("chat:write")).Delete("/conversations/{id}/attachments/{attachmentId}", h.HandleDelete)
	r.With(auth.RequireScope("chat:write")).Patch("/conversations/{id}/attachments/{attachmentId}/mode", h.HandleUpdateMode)
}
