package agents

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/api"
)

func (h *Handler) HandleListDirectory(w http.ResponseWriter, r *http.Request) {
	// Parse optional query params
	q := r.URL.Query().Get("q")
	visibility := r.URL.Query().Get("visibility")

	var workspaceID *uuid.UUID
	if wsIDStr := r.URL.Query().Get("workspace_id"); wsIDStr != "" {
		parsed, err := uuid.Parse(wsIDStr)
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace_id query parameter")
			return
		}
		workspaceID = &parsed
	}

	entries, err := h.store.ListDirectoryEntries(r.Context(), q, visibility, workspaceID)
	if err != nil {
		slog.Error("list directory entries failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list directory entries")
		return
	}

	api.WriteJSON(w, http.StatusOK, entries)
}

func (h *Handler) HandleGetDirectoryEntry(w http.ResponseWriter, r *http.Request) {
	bpID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid blueprint ID")
		return
	}

	entry, err := h.store.GetDirectoryEntry(r.Context(), bpID)
	if err != nil {
		slog.Error("get directory entry failed", "error", err, "blueprint_id", bpID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to get directory entry")
		return
	}
	if entry == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "blueprint not found or not published")
		return
	}

	api.WriteJSON(w, http.StatusOK, entry)
}
