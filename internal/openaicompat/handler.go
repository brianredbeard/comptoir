package openaicompat

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/chat"
	"github.com/redhat/chatplatform/internal/platform/llm"
	"github.com/redhat/chatplatform/pkg/api"
)

// ProviderGetter resolves a model ID to a provider instance.
type ProviderGetter interface {
	GetProviderForModel(ctx context.Context, modelID string) (providers.Provider, string, error)
}

// UsageRecorder validates pricing, checks budgets, and records token usage.
// Same interface as chat.UsageRecorder — duplicated here to avoid circular imports.
type UsageRecorder interface {
	ValidatePricing(ctx context.Context, fullModelID string) error
	GetUserBudget(ctx context.Context, userID uuid.UUID) (budget *float64, resetDay int, currentSpend float64, err error)
	GetActiveOverrideAmount(ctx context.Context, userID uuid.UUID) (overrideUSD *float64, err error)
	Record(ctx context.Context, userID uuid.UUID, workspaceID *uuid.UUID, providerName, modelID string, conversationID, messageID uuid.UUID, inputTokens, outputTokens int) error
}

// Handler serves OpenAI-compatible completion endpoints.
type Handler struct {
	providerGetter ProviderGetter
	modelLister    chat.ModelLister
	usageStore     UsageRecorder
}

// NewHandler creates an OpenAI-compatible handler.
// registry satisfies ProviderGetter. usageStore may be nil (usage tracking disabled).
func NewHandler(registry *llm.ProviderRegistry, modelLister chat.ModelLister, usageStore UsageRecorder) *Handler {
	h := &Handler{
		modelLister: modelLister,
		usageStore:  usageStore,
	}
	if registry != nil {
		h.providerGetter = registry
	}
	return h
}

// HandleChatCompletions handles POST /openai/v1/chat/completions
//
// Scope enforcement note: Only enforced for Personal Access Tokens (PATs).
// Session and OIDC tokens grant full access per auth/scopes.go:25.
func (h *Handler) HandleChatCompletions(w http.ResponseWriter, r *http.Request) {
	var params providers.CompletionParams
	if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	if params.Model == "" {
		writeOpenAIError(w, http.StatusBadRequest, "model is required")
		return
	}

	if len(params.Messages) == 0 {
		writeOpenAIError(w, http.StatusBadRequest, "messages is required and must be non-empty")
		return
	}

	ctx := r.Context()

	// User authentication check
	user := auth.UserFromContext(ctx)
	if user == nil {
		writeOpenAIError(w, http.StatusUnauthorized, "not authenticated")
		return
	}

	// Provider registry check
	if h.providerGetter == nil {
		writeOpenAIError(w, http.StatusServiceUnavailable, "OpenAI-compatible endpoint requires STANDARD or SCALED mode")
		return
	}

	// Pricing validation
	if h.usageStore != nil {
		if err := h.usageStore.ValidatePricing(ctx, params.Model); err != nil {
			writeOpenAIError(w, http.StatusFailedDependency, fmt.Sprintf("model %s is not priced", params.Model))
			return
		}
	}

	// Budget check
	if h.usageStore != nil {
		exceeded, warning := checkUserBudget(ctx, h.usageStore, user.ID)
		if exceeded {
			writeOpenAIError(w, http.StatusPaymentRequired, "monthly budget exceeded")
			return
		}
		if warning != "" {
			w.Header().Set("X-Budget-Warning", warning)
		}
	}

	// Provider dispatch
	provider, resolvedModel, err := h.providerGetter.GetProviderForModel(ctx, params.Model)
	if err != nil {
		writeOpenAIError(w, http.StatusBadGateway, fmt.Sprintf("failed to get provider: %v", err))
		return
	}

	// Update params with resolved model
	params.Model = resolvedModel

	// Route to streaming or non-streaming handler
	if params.Stream {
		h.handleStreaming(w, r, ctx, provider, params, user.ID)
		return
	}

	// Non-streaming completion
	resp, err := provider.Completion(ctx, params)
	if err != nil {
		writeOpenAIError(w, http.StatusBadGateway, fmt.Sprintf("completion failed: %v", err))
		return
	}

	// Record usage
	if h.usageStore != nil && resp.Usage != nil {
		recordUsage(ctx, h.usageStore, user.ID, params.Model, resp.Usage.PromptTokens, resp.Usage.CompletionTokens)
	}

	// Return completion
	api.WriteJSON(w, http.StatusOK, resp)
}

// openaiModel represents a model in OpenAI format
type openaiModel struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}

// HandleListModels handles GET /openai/v1/models
func (h *Handler) HandleListModels(w http.ResponseWriter, r *http.Request) {
	models := []openaiModel{}

	if h.modelLister != nil {
		enabled, err := h.modelLister.ListEnabledModels(r.Context())
		if err != nil {
			slog.Error("failed to list models", "error", err)
			writeOpenAIError(w, http.StatusInternalServerError, "failed to list models: "+err.Error())
			return
		}

		// Map EnabledModelResponse to OpenAI format
		for _, m := range enabled {
			models = append(models, openaiModel{
				ID:      m.ID,
				Object:  "model",
				Created: 0,
				OwnedBy: m.Provider,
			})
		}
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"object": "list",
		"data":   models,
	})
}

// checkUserBudget checks if the user has exceeded their monthly budget.
// Returns (exceeded, warning).
func checkUserBudget(ctx context.Context, store UsageRecorder, userID uuid.UUID) (exceeded bool, warning string) {
	// Check for active override first
	overrideAmount, err := store.GetActiveOverrideAmount(ctx, userID)
	if err != nil {
		slog.Warn("failed to check budget override", "user_id", userID, "error", err)
		// Continue with base budget check on error
	}

	budget, _, currentSpend, err := store.GetUserBudget(ctx, userID)
	if err != nil {
		slog.Warn("failed to check user budget", "user_id", userID, "error", err)
		return false, ""
	}

	// Use override if active, else use base budget
	effectiveBudget := budget
	if overrideAmount != nil {
		effectiveBudget = overrideAmount
	}

	if effectiveBudget == nil {
		return false, ""
	}
	if *effectiveBudget <= 0.0 {
		return false, ""
	}

	threshold := currentSpend / *effectiveBudget

	if threshold >= 1.0 {
		return true, ""
	}
	if threshold >= 0.8 {
		return false, fmt.Sprintf("Approaching monthly budget limit (%.0f%% used)", threshold*100)
	}
	return false, ""
}

// recordUsage records token usage for a stateless completion.
// Handles provider/model splitting and passes nil for conversation/message IDs.
func recordUsage(ctx context.Context, store UsageRecorder, userID uuid.UUID, fullModelID string, promptTokens, completionTokens int) {
	// The model ID may be in different formats:
	// - "provider_name/model_id" (from our model picker, e.g. "gemini/models/gemini-2.5-flash")
	// - "models/gemini-2.5-flash" (raw from Gemini API — "models" is NOT a provider name)
	// - "tinyllama:latest" (raw from ramalama/vLLM — no "/" at all)
	// Strategy: pass empty provider and the raw model ID; let Record() look up by model_id alone
	providerName := ""
	modelID := fullModelID

	// If format is "real_provider/model_id", try splitting
	parts := strings.SplitN(fullModelID, "/", 2)
	if len(parts) == 2 && parts[0] != "models" {
		// First part is a real provider name (not the Gemini "models" prefix)
		providerName = parts[0]
		modelID = parts[1]
	}

	// Record usage with nil workspace, conversation, and message IDs (stateless completions)
	nilUUID := uuid.Nil
	if err := store.Record(ctx, userID, nil, providerName, modelID, nilUUID, nilUUID, promptTokens, completionTokens); err != nil {
		slog.Warn("failed to record usage", "error", err, "provider", providerName, "model", modelID)
	}
}

// handleStreaming handles streaming completions using OpenAI SSE format.
// Writes data: {json}\n\n lines and terminates with data: [DONE]\n\n.
func (h *Handler) handleStreaming(w http.ResponseWriter, r *http.Request, ctx context.Context, provider providers.Provider, params providers.CompletionParams, userID uuid.UUID) {
	// Check for Flusher support
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeOpenAIError(w, http.StatusInternalServerError, "streaming not supported by this server")
		return
	}

	// Set SSE headers
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	// Enable streaming with usage tracking
	params.Stream = true
	// Only set IncludeUsage if client didn't provide StreamOptions
	if params.StreamOptions == nil {
		params.StreamOptions = &providers.StreamOptions{IncludeUsage: true}
	}
	// Respect client's choice if they provided StreamOptions

	// Start the stream
	chunks, errs := provider.CompletionStream(ctx, params)

	// Accumulate usage from chunks
	var promptTokens, completionTokens int

	// Process chunks
	for chunk := range chunks {
		// Accumulate usage if present
		if chunk.Usage != nil {
			promptTokens += chunk.Usage.PromptTokens
			completionTokens += chunk.Usage.CompletionTokens
		}

		// Marshal chunk to JSON
		data, err := json.Marshal(chunk)
		if err != nil {
			slog.Warn("failed to marshal chunk", "error", err)
			continue
		}

		// Write as SSE data event
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			slog.Warn("failed to write chunk", "error", err)
			return
		}
		flusher.Flush()
	}

	// Check for stream errors
	select {
	case err := <-errs:
		if err != nil {
			// Write error as a data event
			errData := map[string]interface{}{
				"error": map[string]string{
					"message": err.Error(),
					"type":    "provider_error",
				},
			}
			if data, marshalErr := json.Marshal(errData); marshalErr == nil {
				fmt.Fprintf(w, "data: %s\n\n", data)
				flusher.Flush()
			}
		}
	default:
	}

	// Write [DONE] terminator
	fmt.Fprintf(w, "data: [DONE]\n\n")
	flusher.Flush()

	// Record usage after stream completes
	if h.usageStore != nil && (promptTokens > 0 || completionTokens > 0) {
		recordUsage(ctx, h.usageStore, userID, params.Model, promptTokens, completionTokens)
	}
}
