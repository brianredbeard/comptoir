package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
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

// inlineSafeMimeTypes is the allowlist of inert raster image types that may be
// served with Content-Disposition: inline. All other types — including
// image/svg+xml, text/html, application/xhtml+xml, and any *+xml — are forced to
// download to prevent script execution in the app origin (stored XSS). MimeType
// is client-supplied at upload time, so it must never be trusted for inline
// rendering via a broad image/* match.
var inlineSafeMimeTypes = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/gif":  true,
	"image/webp": true,
}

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

// canEditConversation reports whether the user holds the "edit" permission on the
// conversation. A checker error is treated as denial (fail closed). Callers should
// return a 404 (not 403) on denial to avoid disclosing conversation existence.
func (h *AttachmentHandler) canEditConversation(r *http.Request, convID, userID uuid.UUID) bool {
	allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
		ResourceType: "conversation",
		ResourceID:   convID.String(),
		Permission:   "edit",
		SubjectType:  "user",
		SubjectID:    userID.String(),
	})
	return err == nil && allowed
}

// canViewConversation reports whether the user holds "view" on the conversation.
// Used to gate read-only attachment listing (TM-024). Fails closed: a nil checker
// or a checker error is treated as denial.
func (h *AttachmentHandler) canViewConversation(r *http.Request, convID, userID uuid.UUID) bool {
	if h.checker == nil {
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
	if !h.canEditConversation(r, convID, user.ID) {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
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

	// Get MIME type for image validation
	mimeType := header.Header.Get("Content-Type")
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	// Validate image dimensions for image uploads (TM-023)
	if err := ValidateImageDimensions(content, mimeType); err != nil {
		slog.Warn("image dimension validation failed", "filename", header.Filename, "error", err)
		api.WriteError(w, http.StatusBadRequest, "IMAGE_INVALID", "image dimensions exceed allowed limits")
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
		URL:        fmt.Sprintf("/api/v1/conversations/%s/attachments/%s/download", convID, att.ID),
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

	if !h.canViewConversation(r, convID, user.ID) {
		api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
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

	attID, err := uuid.Parse(chi.URLParam(r, "attachmentId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ATTACHMENT_ID", "invalid attachment ID")
		return
	}

	// Authorization check — need edit permission on the conversation to delete attachments
	if !h.canEditConversation(r, convID, user.ID) {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "attachment not found")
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

	// Authorization check — need edit permission on the conversation to change mode
	if !h.canEditConversation(r, convID, user.ID) {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "attachment not found")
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

// HandleDownload handles GET /conversations/{id}/attachments/{attachmentId}/download.
//
// Conversation view authorization is enforced by the route dispatcher (the
// Permission policy keyed on {id}); this handler does NOT repeat the ReBAC check.
// It DOES enforce sub-resource binding — the attachment must belong to the
// conversation named in the path — and re-validates the resolved on-disk path
// stays within the upload directory before streaming (defence-in-depth against
// path traversal, mirroring HandleUpload). Any lookup/binding/traversal/missing-file
// failure returns 404 (not 403) so we never disclose an attachment's existence
// under another conversation.
func (h *AttachmentHandler) HandleDownload(w http.ResponseWriter, r *http.Request) {
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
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

	// Re-validate the resolved path is within the upload directory. StoragePath is
	// server-generated as <conv>/<att>/<filename>, but never trust stored data.
	fullPath := filepath.Join(h.uploadDir, att.StoragePath)
	absUploadDir, _ := filepath.Abs(h.uploadDir)
	absFullPath, _ := filepath.Abs(fullPath)
	if !strings.HasPrefix(absFullPath, absUploadDir+string(filepath.Separator)) {
		slog.Error("attachment path escapes upload dir, refusing download", "path", att.StoragePath)
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "attachment not found")
		return
	}

	f, err := os.Open(absFullPath)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "attachment not found")
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "attachment not found")
		return
	}

	mimeType := att.MimeType
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", mimeType)
	// Defense-in-depth: prevent MIME sniffing and neutralize any active content
	// (scripts in SVG/HTML/XML) if it is ever rendered in a browser context.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	// Authorized attachment content is per-user; keep it out of shared caches and
	// proxies so it is never served to an unauthorized client.
	w.Header().Set("Cache-Control", "private, no-store")

	// Only a strict allowlist of inert raster image types render inline. Everything
	// else — notably image/svg+xml, text/html, application/xhtml+xml, and any
	// *+xml type (all of which can carry script) — is forced to download so it can
	// never execute in the app origin. MimeType is client-supplied, so the broad
	// image/* prefix must NOT be trusted for inline rendering (stored XSS).
	if inlineSafeMimeTypes[mimeType] {
		w.Header().Set("Content-Disposition", "inline")
	} else {
		safeName := filepath.Base(att.Filename)
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", safeName))
	}

	// ServeContent respects the Content-Type we set and adds Range/ETag support.
	http.ServeContent(w, r, att.Filename, info.ModTime(), f)
}

// RegisterAttachmentRoutes mounts attachment routes
func (h *AttachmentHandler) RegisterAttachmentRoutes(r chi.Router) {
	r.With(auth.RequireScope("chat:write")).Post("/conversations/{id}/attachments", h.HandleUpload)
	r.With(auth.RequireScope("chat:read")).Get("/conversations/{id}/attachments", h.HandleList)
	r.With(auth.RequireScope("chat:read")).Get("/conversations/{id}/attachments/{attachmentId}/download", h.HandleDownload)
	r.With(auth.RequireScope("chat:write")).Delete("/conversations/{id}/attachments/{attachmentId}", h.HandleDelete)
	r.With(auth.RequireScope("chat:write")).Patch("/conversations/{id}/attachments/{attachmentId}/mode", h.HandleUpdateMode)
}
