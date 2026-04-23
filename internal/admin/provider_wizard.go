package admin

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/redhat/chatplatform/pkg/api"
)

// TestProviderRequest represents a request to test provider credentials
type TestProviderRequest struct {
	Type        string            `json:"type"`        // openai, anthropic, vertexai, vllm, ramalama, custom
	Credentials map[string]string `json:"credentials"` // type-specific credentials
}

// DiscoveredModel represents a model discovered during provider test
type DiscoveredModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// TestProviderResponse represents the result of testing provider credentials
type TestProviderResponse struct {
	Success bool              `json:"success"`
	Models  []DiscoveredModel `json:"models,omitempty"`
	Error   string            `json:"error,omitempty"`
}

// ProviderTester defines the interface for testing provider credentials
type ProviderTester interface {
	TestProviderCredentials(ctx context.Context, providerType string, credentials map[string]string) ([]string, error)
}

// WizardHandler handles provider wizard endpoints
type WizardHandler struct {
	tester ProviderTester
}

// NewWizardHandler creates a new wizard handler
func NewWizardHandler(tester ProviderTester) *WizardHandler {
	return &WizardHandler{tester: tester}
}

// HandleTestProvider validates provider credentials by calling any-llm-go directly
func (h *WizardHandler) HandleTestProvider(w http.ResponseWriter, r *http.Request) {
	var req TestProviderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Validate required fields
	if req.Type == "" {
		api.WriteError(w, http.StatusBadRequest, "MISSING_TYPE", "provider type is required")
		return
	}

	if h.tester == nil {
		api.WriteError(w, http.StatusServiceUnavailable, "NOT_AVAILABLE", "provider testing not available in this mode")
		return
	}

	// Test provider credentials via any-llm-go
	modelIDs, err := h.tester.TestProviderCredentials(r.Context(), req.Type, req.Credentials)
	if err != nil {
		slog.Error("test provider failed", "error", err, "type", req.Type)
		api.WriteJSON(w, http.StatusOK, TestProviderResponse{
			Success: false,
			Error:   err.Error(),
		})
		return
	}

	// Convert model IDs to DiscoveredModel format
	models := make([]DiscoveredModel, len(modelIDs))
	for i, id := range modelIDs {
		models[i] = DiscoveredModel{ID: id, Name: id}
	}

	api.WriteJSON(w, http.StatusOK, TestProviderResponse{
		Success: true,
		Models:  models,
	})
}
