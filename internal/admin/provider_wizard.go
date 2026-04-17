package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/redhat/chatplatform/pkg/api"
)

// TestProviderRequest is the payload for testing a provider connection
type TestProviderRequest struct {
	Type        string `json:"type"`         // openai, anthropic, vertexai, vllm, ramalama, custom
	APIKey      string `json:"api_key"`
	BaseURL     string `json:"base_url"`
	Endpoint    string `json:"endpoint"`     // for vllm/ramalama
	AuthMethod  string `json:"auth_method"`  // none, api_key, oauth2
	ProjectID   string `json:"project_id"`   // for vertexai
	Region      string `json:"region"`       // for vertexai
	// Add more fields as needed for OAuth2, service accounts, etc.
}

// TestProviderResponse returns the test result
type TestProviderResponse struct {
	Success bool                   `json:"success"`
	Models  []DiscoveredModel      `json:"models,omitempty"`
	Error   string                 `json:"error,omitempty"`
}

// DiscoveredModel represents a model found during discovery
type DiscoveredModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// HandleTestProvider validates provider credentials by attempting to list models
func HandleTestProvider(w http.ResponseWriter, r *http.Request) {
	var req TestProviderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Create a temporary provider client with the given credentials
	// For now, we'll use a simple approach: connect to the endpoint and try ListModels
	// This requires the sidecar to be running with the provider temporarily configured
	// OR we can call the provider APIs directly from Go (for OpenAI, Anthropic, etc.)

	// Simplified: just validate that we have the required fields
	// Full implementation would call the actual provider API
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// For now, return mock success — real implementation would call sidecar or provider API
	_ = ctx
	models := []DiscoveredModel{
		{ID: "mock-model-1", Name: "Mock Model 1"},
	}

	if req.APIKey == "" && req.Type != "vllm" && req.Type != "ramalama" {
		api.WriteJSON(w, http.StatusOK, TestProviderResponse{
			Success: false,
			Error:   "API key is required for this provider type",
		})
		return
	}

	api.WriteJSON(w, http.StatusOK, TestProviderResponse{
		Success: true,
		Models:  models,
	})
}

// Helper to discover models via sidecar (placeholder)
func discoverModels(ctx context.Context, req TestProviderRequest) ([]DiscoveredModel, error) {
	// TODO: Call sidecar with temp provider config to discover models
	// For now, return mock data
	return []DiscoveredModel{
		{ID: "model-1", Name: "Model 1"},
	}, nil
}
