package openaicompat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/policy"
	oaiproto "github.com/redhat/chatplatform/pkg/aigateway/protocol/openai"
	"github.com/redhat/chatplatform/pkg/aigateway/runtime"
	"github.com/redhat/chatplatform/pkg/aigateway/tools"
	"github.com/redhat/chatplatform/pkg/api"
)

// maxCompletionBodyBytes bounds request bodies on the OpenAI-compatible
// endpoints to prevent memory-exhaustion from oversized JSON payloads.
const maxCompletionBodyBytes = 4 << 20 // 4 MiB

// maxStreamDuration caps the wall-clock lifetime of a single streaming
// completion. The server leaves WriteTimeout unset for SSE, so this per-stream
// deadline bounds how long a stalled upstream can hold resources (TM-015).
const maxStreamDuration = 10 * time.Minute

// Handler serves OpenAI-compatible completion endpoints.
type Handler struct {
	runtime        *runtime.Runtime
	responseStore  ResponseStore
	gatewayPolicy  policy.Evaluator // preflight policy for endpoints that bypass runtime.Execute
	headersEnabled bool             // Phase 8B: feature flag for X-Gateway-* headers
}

// HandlerOption configures a Handler.
type HandlerOption func(*Handler)

// WithResponseStore sets the response store for conversation chaining.
func WithResponseStore(store ResponseStore) HandlerOption {
	return func(h *Handler) {
		h.responseStore = store
	}
}

// WithGatewayPolicy sets the policy evaluator for read-only endpoints (models list/detail)
// that bypass runtime.Execute but still need gateway_endpoint#invoke checks.
func WithGatewayPolicy(p policy.Evaluator) HandlerOption {
	return func(h *Handler) {
		h.gatewayPolicy = p
	}
}

// WithGatewayHeaders enables X-Gateway-* response headers (Phase 8B, default: false).
func WithGatewayHeaders(enabled bool) HandlerOption {
	return func(h *Handler) {
		h.headersEnabled = enabled
	}
}

// NewHandler creates an OpenAI-compatible handler.
func NewHandler(rt *runtime.Runtime, opts ...HandlerOption) *Handler {
	h := &Handler{runtime: rt}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// ResponseStore interface for conversation chaining (from protocol/openai package).
type ResponseStore interface {
	Get(id string, principalID string, workspaceID string) (*oaiproto.StoredResponse, error)
	Put(resp *oaiproto.StoredResponse) error
}

// extractPrincipal extracts the core.Principal and optional workspace ID from the request.
// Returns an error if authentication is missing or invalid.
func extractPrincipal(r *http.Request) (core.Principal, *uuid.UUID, error) {
	ctx := r.Context()

	// Principal authentication check
	principalCtx := auth.PrincipalFromContext(ctx)
	if principalCtx == nil {
		return core.Principal{}, nil, fmt.Errorf("not authenticated")
	}

	// Construct gateway principal
	var principalID uuid.UUID
	if principalCtx.UserID != nil {
		principalID = *principalCtx.UserID
	} else if principalCtx.ServiceAccountID != nil {
		principalID = *principalCtx.ServiceAccountID
	} else {
		return core.Principal{}, nil, fmt.Errorf("principal has no ID")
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
			return core.Principal{}, nil, fmt.Errorf("invalid X-Workspace-ID: must be a valid UUID")
		}
		workspaceID = &parsed
	}

	// Gateway keys are workspace-scoped credentials. Bind the request to the
	// key's own workspace: never let a client-supplied X-Workspace-ID widen the
	// key's scope to another of the owner's workspaces, and never let an omitted
	// header drop the request to personal mode (which would evade the workspace
	// budget). Reject a mismatched override outright.
	if principalCtx.AuthMethod == auth.AuthMethodGatewayKey {
		if principalCtx.GatewayKeyWorkspaceID == nil {
			return core.Principal{}, nil, fmt.Errorf("gateway key is not bound to a workspace")
		}
		bound := *principalCtx.GatewayKeyWorkspaceID
		if workspaceID != nil && *workspaceID != bound {
			return core.Principal{}, nil, fmt.Errorf("X-Workspace-ID does not match the gateway key's workspace")
		}
		workspaceID = &bound
	}

	return principal, workspaceID, nil
}

// HandleChatCompletions handles POST /openai/v1/chat/completions
//
// Scope enforcement note: Only enforced for Personal Access Tokens (PATs).
// Session and OIDC tokens grant full access per auth/scopes.go:25.
func (h *Handler) HandleChatCompletions(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxCompletionBodyBytes)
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

	// Extract principal and workspace ID
	principal, workspaceID, err := extractPrincipal(r)
	if err != nil {
		if err.Error() == "not authenticated" || err.Error() == "principal has no ID" {
			oaiproto.WriteError(w, http.StatusUnauthorized, err.Error())
		} else {
			oaiproto.WriteError(w, http.StatusBadRequest, err.Error())
		}
		return
	}

	// Build gateway context (extracts X-Chargeback-Tags header)
	gatewayCtx, err := buildGatewayContext(r, principal, workspaceID, EndpointChatCompletions)
	if err != nil {
		// Chargeback tag validation failure
		oaiproto.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Extract tool IDs from request
	var toolIDs []string
	if len(params.Tools) > 0 {
		var extractErr error
		toolIDs, extractErr = tools.ExtractToolIDsFromParams(params.Tools)
		if extractErr != nil {
			oaiproto.WriteError(w, http.StatusBadRequest, extractErr.Error())
			return
		}
	}

	// Route to streaming or non-streaming
	if params.Stream {
		h.handleStreaming(w, ctx, principal, workspaceID, params, gatewayCtx, toolIDs)
		return
	}

	// Non-streaming completion via runtime
	result, err := h.runtime.Execute(ctx, principal, workspaceID, params, gatewayCtx, toolIDs)
	if err != nil {
		h.writeRuntimeError(w, r.Context(), err)
		return
	}

	// Set budget warning header if present
	if result.BudgetWarning != "" {
		w.Header().Set("X-Budget-Warning", result.BudgetWarning)
	}

	// Phase 8B: set gateway routing metadata headers
	oaiproto.SetGatewayHeaders(w, result.RouteOutcome, h.headersEnabled)

	// Return completion
	api.WriteJSON(w, http.StatusOK, result.Response)
}

// handleStreaming handles streaming completions via runtime.
func (h *Handler) handleStreaming(w http.ResponseWriter, ctx context.Context, principal core.Principal, workspaceID *uuid.UUID, params providers.CompletionParams, gatewayCtx core.GatewayContext, toolIDs []string) {
	// Phase 8B: Pre-flight Flusher check before ExecuteStream to eliminate SSEWriter failure path
	if _, ok := w.(http.Flusher); !ok {
		oaiproto.WriteError(w, http.StatusInternalServerError, "streaming not supported by this server")
		return
	}

	// Cap streaming wall-clock so a stalled upstream cannot hold the stream open
	// indefinitely (TM-015).
	ctx, cancel := context.WithTimeout(ctx, maxStreamDuration)
	defer cancel()

	// Execute stream via runtime
	result, err := h.runtime.ExecuteStream(ctx, principal, workspaceID, params, gatewayCtx, toolIDs)
	if err != nil {
		h.writeRuntimeError(w, ctx, err)
		return
	}

	// Set budget warning header if present
	if result.BudgetWarning != "" {
		w.Header().Set("X-Budget-Warning", result.BudgetWarning)
	}

	// Phase 8B: set gateway routing metadata headers (before SSEWriter sets Content-Type)
	oaiproto.SetGatewayHeaders(w, result.RouteOutcome, h.headersEnabled)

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

// gatewayErrorRef logs err with the request correlation ID and returns a
// generic client message referencing it, so internal error detail from the
// gateway/provider path is not disclosed to OpenAI-API clients (TM-013).
func gatewayErrorRef(ctx context.Context, logMsg string, err error) string {
	reqID := chimw.GetReqID(ctx)
	slog.Error(logMsg, "error", err, "request_id", reqID)
	if reqID != "" {
		return "internal gateway error (ref: " + reqID + ")"
	}
	return "internal gateway error"
}

// writeRuntimeError maps runtime errors to HTTP status codes. Client-actionable
// (4xx) errors keep their message; server-side (5xx) errors are genericized via
// gatewayErrorRef so upstream detail is not leaked (TM-013).
func (h *Handler) writeRuntimeError(w http.ResponseWriter, ctx context.Context, err error) {
	switch {
	case errors.Is(err, policy.ErrPolicyDenied):
		oaiproto.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, core.ErrUnauthorized):
		oaiproto.WriteError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, core.ErrBudgetExceeded):
		oaiproto.WriteError(w, http.StatusPaymentRequired, "monthly budget exceeded")
	case errors.Is(err, core.ErrGuardrailViolation):
		oaiproto.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, core.ErrPricingNotConfigured):
		oaiproto.WriteError(w, http.StatusFailedDependency, err.Error())
	case errors.Is(err, core.ErrAliasAmbiguous):
		// Check for structured error with candidates
		var ambigErr *core.AmbiguousAliasError
		if errors.As(err, &ambigErr) {
			// Structured response with candidates
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			resp := map[string]interface{}{
				"error": map[string]interface{}{
					"message":    fmt.Sprintf("model alias %q is ambiguous", ambigErr.Alias),
					"type":       "invalid_request_error",
					"code":       "MODEL_ALIAS_AMBIGUOUS",
					"candidates": ambigErr.Candidates,
				},
			}
			json.NewEncoder(w).Encode(resp)
		} else {
			oaiproto.WriteError(w, http.StatusUnprocessableEntity, "model alias is ambiguous")
		}
	case errors.Is(err, core.ErrNotConfigured):
		oaiproto.WriteError(w, http.StatusServiceUnavailable, "OpenAI-compatible endpoint requires STANDARD or SCALED mode")
	case errors.Is(err, core.ErrRouteNotFound):
		oaiproto.WriteError(w, http.StatusBadGateway, gatewayErrorRef(ctx, "route not found", err))
	case errors.Is(err, core.ErrProviderUnavailable):
		oaiproto.WriteError(w, http.StatusBadGateway, gatewayErrorRef(ctx, "provider unavailable", err))
	default:
		oaiproto.WriteError(w, http.StatusBadGateway, gatewayErrorRef(ctx, "gateway error", err))
	}
}

// HandleListModels handles GET /openai/v1/models
func (h *Handler) HandleListModels(w http.ResponseWriter, r *http.Request) {
	// Preflight policy check — this endpoint bypasses runtime.Execute so we
	// evaluate the gateway policy pipeline directly for endpoint authorization.
	if h.gatewayPolicy != nil {
		principal, workspaceID, err := extractPrincipal(r)
		if err != nil {
			if err.Error() == "not authenticated" || err.Error() == "principal has no ID" {
				oaiproto.WriteError(w, http.StatusUnauthorized, err.Error())
			} else {
				oaiproto.WriteError(w, http.StatusBadRequest, err.Error())
			}
			return
		}
		gatewayCtx, err := buildGatewayContext(r, principal, workspaceID, EndpointModelList)
		if err != nil {
			oaiproto.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		policyReq := &policy.Request{
			Principal:      principal,
			WorkspaceID:    workspaceID,
			GatewayContext: gatewayCtx,
		}
		if err := h.gatewayPolicy.EvaluatePreflight(r.Context(), policyReq); err != nil {
			h.writeRuntimeError(w, r.Context(), err)
			return
		}
	}

	modelInfos, err := h.runtime.ListModels(r.Context())
	if err != nil {
		oaiproto.WriteError(w, http.StatusInternalServerError, gatewayErrorRef(r.Context(), "failed to list models", err))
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

// HandleGetModel handles GET /openai/v1/models/{id}
// Returns enriched model detail with capability metadata.
func (h *Handler) HandleGetModel(w http.ResponseWriter, r *http.Request) {
	// Preflight policy check — this endpoint bypasses runtime.Execute so we
	// evaluate the gateway policy pipeline directly for endpoint authorization.
	if h.gatewayPolicy != nil {
		principal, workspaceID, err := extractPrincipal(r)
		if err != nil {
			if err.Error() == "not authenticated" || err.Error() == "principal has no ID" {
				oaiproto.WriteError(w, http.StatusUnauthorized, err.Error())
			} else {
				oaiproto.WriteError(w, http.StatusBadRequest, err.Error())
			}
			return
		}
		gatewayCtx, err := buildGatewayContext(r, principal, workspaceID, EndpointModelDetail)
		if err != nil {
			oaiproto.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		policyReq := &policy.Request{
			Principal:      principal,
			WorkspaceID:    workspaceID,
			GatewayContext: gatewayCtx,
		}
		if err := h.gatewayPolicy.EvaluatePreflight(r.Context(), policyReq); err != nil {
			h.writeRuntimeError(w, r.Context(), err)
			return
		}
	}

	// Extract model ID from wildcard path parameter
	// Route is registered as "/models/*" under "/openai/v1"
	// chi.URLParam extracts the wildcard portion (e.g., "gemini/models/gemini-2.5-flash" or "gpt-4o")
	rawInput := chi.URLParam(r, "*")

	if rawInput == "" {
		oaiproto.WriteError(w, http.StatusBadRequest, "model ID is required")
		return
	}

	// Resolve alias to composite ID (workspace-aware)
	// Reject invalid X-Workspace-ID (consistent with chat/responses handlers)
	var workspaceID *uuid.UUID
	_, wsID, err := extractPrincipal(r)
	if err != nil {
		oaiproto.WriteError(w, http.StatusBadRequest, fmt.Sprintf("invalid request context: %v", err))
		return
	}
	workspaceID = wsID

	resolved, err := h.runtime.ResolveModel(r.Context(), rawInput, workspaceID)
	if err != nil {
		h.writeRuntimeError(w, r.Context(), err)
		return
	}

	// Use resolved composite ID for catalog lookup
	compositeID := resolved.ProviderName + "/" + resolved.UpstreamModelID
	detail, err := h.runtime.GetModel(r.Context(), compositeID)
	if err != nil {
		if errors.Is(err, core.ErrModelNotFound) {
			oaiproto.WriteError(w, http.StatusNotFound, fmt.Sprintf("model %q not found", rawInput))
			return
		}
		oaiproto.WriteError(w, http.StatusInternalServerError, gatewayErrorRef(r.Context(), "failed to get model", err))
		return
	}

	resp := oaiproto.ModelDetailResponse{
		ID:      detail.ID,
		Object:  "model",
		Created: detail.CreatedAt,
		OwnedBy: detail.Provider,
		Capabilities: oaiproto.ModelCapabilities{
			SupportsTools:    detail.Capabilities.SupportsTools,
			MaxContextTokens: detail.Capabilities.MaxContextTokens,
		},
	}

	oaiproto.WriteJSON(w, http.StatusOK, resp)
}
