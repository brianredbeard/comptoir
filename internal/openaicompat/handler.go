package openaicompat

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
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
func (h *Handler) HandleChatCompletions(w http.ResponseWriter, r *http.Request) {
	var params providers.CompletionParams
	if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid request body: "+err.Error())
		return
	}

	if params.Model == "" {
		api.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "model is required")
		return
	}

	if len(params.Messages) == 0 {
		api.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "messages is required and must be non-empty")
		return
	}

	// TODO: provider dispatch, pricing, budget, usage (Task 2)
	api.WriteError(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "not yet implemented")
}

// HandleListModels handles GET /openai/v1/models
func (h *Handler) HandleListModels(w http.ResponseWriter, r *http.Request) {
	api.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"object": "list",
		"data":   []interface{}{},
	})
}
