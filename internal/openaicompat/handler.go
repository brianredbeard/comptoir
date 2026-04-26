package openaicompat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/policy"
	"github.com/redhat/chatplatform/pkg/aigateway/runtime"
	"github.com/redhat/chatplatform/pkg/api"
	oaiproto "github.com/redhat/chatplatform/pkg/aigateway/protocol/openai"
)

// Handler serves OpenAI-compatible completion endpoints.
type Handler struct {
	runtime *runtime.Runtime
}

// NewHandler creates an OpenAI-compatible handler.
func NewHandler(rt *runtime.Runtime) *Handler {
	return &Handler{runtime: rt}
}

// HandleChatCompletions handles POST /openai/v1/chat/completions
//
// Scope enforcement note: Only enforced for Personal Access Tokens (PATs).
// Session and OIDC tokens grant full access per auth/scopes.go:25.
func (h *Handler) HandleChatCompletions(w http.ResponseWriter, r *http.Request) {
	var params providers.CompletionParams
	if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
		oaiproto.WriteError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	if params.Model == "" {
		oaiproto.WriteError(w, http.StatusBadRequest, "model is required")
		return
	}

	if len(params.Messages) == 0 {
		oaiproto.WriteError(w, http.StatusBadRequest, "messages is required and must be non-empty")
		return
	}

	ctx := r.Context()

	// Principal authentication check
	principalCtx := auth.PrincipalFromContext(ctx)
	if principalCtx == nil {
		oaiproto.WriteError(w, http.StatusUnauthorized, "not authenticated")
		return
	}

	// Construct gateway principal
	var principalID uuid.UUID
	if principalCtx.UserID != nil {
		principalID = *principalCtx.UserID
	} else if principalCtx.ServiceAccountID != nil {
		principalID = *principalCtx.ServiceAccountID
	} else {
		oaiproto.WriteError(w, http.StatusUnauthorized, "principal has no ID")
		return
	}

	principal := core.Principal{
		ID:          principalID,
		SubjectType: core.SubjectType(principalCtx.PrincipalType),
		AuthMethod:  core.AuthMethod(principalCtx.AuthMethod),
		Scopes:      principalCtx.Scopes,
	}

	// Parse optional X-Workspace-ID header
	var workspaceID *uuid.UUID
	if wsHeader := r.Header.Get("X-Workspace-ID"); wsHeader != "" {
		parsed, err := uuid.Parse(wsHeader)
		if err != nil {
			oaiproto.WriteError(w, http.StatusBadRequest, "invalid X-Workspace-ID: must be a valid UUID")
			return
		}
		workspaceID = &parsed
	}

	// Route to streaming or non-streaming
	if params.Stream {
		h.handleStreaming(w, ctx, principal, workspaceID, params)
		return
	}

	// Non-streaming completion via runtime
	result, err := h.runtime.Execute(ctx, principal, workspaceID, params)
	if err != nil {
		h.writeRuntimeError(w, err)
		return
	}

	// Set budget warning header if present
	if result.BudgetWarning != "" {
		w.Header().Set("X-Budget-Warning", result.BudgetWarning)
	}

	// Return completion
	api.WriteJSON(w, http.StatusOK, result.Response)
}

// handleStreaming handles streaming completions via runtime.
func (h *Handler) handleStreaming(w http.ResponseWriter, ctx context.Context, principal core.Principal, workspaceID *uuid.UUID, params providers.CompletionParams) {
	// Execute stream via runtime
	result, err := h.runtime.ExecuteStream(ctx, principal, workspaceID, params)
	if err != nil {
		h.writeRuntimeError(w, err)
		return
	}

	// Set budget warning header if present
	if result.BudgetWarning != "" {
		w.Header().Set("X-Budget-Warning", result.BudgetWarning)
	}

	// Create SSE writer
	sseWriter, err := oaiproto.NewSSEWriter(w)
	if err != nil {
		oaiproto.WriteError(w, http.StatusInternalServerError, "streaming not supported by this server")
		return
	}

	// Forward chunks
	for chunk := range result.Chunks {
		if err := sseWriter.WriteChunk(chunk); err != nil {
			slog.Warn("failed to write chunk", "error", err)
			return
		}
	}

	// Check for stream errors
	for err := range result.Errors {
		if writeErr := sseWriter.WriteStreamError(err); writeErr != nil {
			slog.Warn("failed to write stream error", "error", writeErr)
		}
	}

	// Write [DONE] terminator
	if err := sseWriter.WriteDone(); err != nil {
		slog.Warn("failed to write done", "error", err)
	}
}

// writeRuntimeError maps runtime errors to HTTP status codes.
func (h *Handler) writeRuntimeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, policy.ErrPolicyDenied):
		oaiproto.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, core.ErrUnauthorized):
		oaiproto.WriteError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, core.ErrBudgetExceeded):
		oaiproto.WriteError(w, http.StatusPaymentRequired, "monthly budget exceeded")
	case errors.Is(err, core.ErrPricingNotConfigured):
		oaiproto.WriteError(w, http.StatusFailedDependency, err.Error())
	case errors.Is(err, core.ErrNotConfigured):
		oaiproto.WriteError(w, http.StatusServiceUnavailable, "OpenAI-compatible endpoint requires STANDARD or SCALED mode")
	case errors.Is(err, core.ErrRouteNotFound):
		oaiproto.WriteError(w, http.StatusBadGateway, fmt.Sprintf("route error: %v", err))
	case errors.Is(err, core.ErrProviderUnavailable):
		oaiproto.WriteError(w, http.StatusBadGateway, fmt.Sprintf("provider error: %v", err))
	default:
		oaiproto.WriteError(w, http.StatusBadGateway, fmt.Sprintf("gateway error: %v", err))
	}
}

// HandleListModels handles GET /openai/v1/models
func (h *Handler) HandleListModels(w http.ResponseWriter, r *http.Request) {
	modelInfos, err := h.runtime.ListModels(r.Context())
	if err != nil {
		slog.Error("failed to list models", "error", err)
		oaiproto.WriteError(w, http.StatusInternalServerError, "failed to list models: "+err.Error())
		return
	}

	// Map core.ModelInfo to OpenAI format
	models := make([]oaiproto.Model, 0, len(modelInfos))
	for _, m := range modelInfos {
		models = append(models, oaiproto.Model{
			ID:      m.ID,
			Object:  "model",
			Created: 0,
			OwnedBy: m.Provider,
		})
	}

	resp := oaiproto.ModelListResponse{
		Object: "list",
		Data:   models,
	}
	oaiproto.WriteJSON(w, http.StatusOK, resp)
}

