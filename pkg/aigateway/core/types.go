package core

import "github.com/google/uuid"

// SubjectType identifies the kind of authenticated actor.
type SubjectType string

const (
	SubjectTypeUser           SubjectType = "user"
	SubjectTypeServiceAccount SubjectType = "service_account"
)

// AuthMethod identifies how the principal was authenticated.
type AuthMethod string

const (
	AuthMethodSession          AuthMethod = "session"
	AuthMethodOIDCBearer       AuthMethod = "oidc_bearer"
	AuthMethodPAT              AuthMethod = "pat"
	AuthMethodClientCredential AuthMethod = "client_credentials"
)

// Principal represents the authenticated actor at the gateway boundary.
// Mirrors internal/auth.PrincipalContext for service-account and ReBAC support.
type Principal struct {
	ID          uuid.UUID   // user ID or service account ID
	SubjectType SubjectType // "user" | "service_account"
	AuthMethod  AuthMethod  // how the principal authenticated
	Scopes      []string    // PAT scopes (nil for session/OIDC)
}

// BudgetResult contains budget enforcement results.
type BudgetResult struct {
	Exceeded bool   // true if budget is exhausted
	Warning  string // warning message when approaching limit (e.g., "80% used")
}

// UsageEvent contains token usage data for recording.
type UsageEvent struct {
	UserID         uuid.UUID  // user or service account ID
	WorkspaceID    *uuid.UUID // workspace ID (nil for stateless completions)
	ProviderName   string     // provider name (e.g., "gemini", "ramalama")
	ModelID        string     // model ID as seen by the provider
	ConversationID uuid.UUID  // conversation ID (uuid.Nil for stateless)
	MessageID      uuid.UUID  // message ID (uuid.Nil for stateless)
	InputTokens    int        // prompt tokens
	OutputTokens   int        // completion tokens
}

// ModelInfo represents a model in the catalog.
type ModelInfo struct {
	ID       string // model ID (e.g., "gemini/models/gemini-2.5-flash")
	Name     string // display name
	Provider string // provider name
}

// Deployment represents a specific model served by a specific provider.
// Maps to provider_models table rows and SpiceDB model_deployment resources.
type Deployment struct {
	ID                 uuid.UUID // provider_models.id — maps to SpiceDB model_deployment resource
	ProviderName       string    // provider name (from model_providers.name)
	ProviderType       string    // provider type (from model_providers.type)
	ModelID            string    // upstream model name (e.g., "models/gemini-2.5-flash"), NOT composite provider/model format
	DisplayName        string    // display name for UI
	Enabled            bool      // is_enabled flag
	CostPerInputToken  float64   // cost per input token
	CostPerOutputToken float64   // cost per output token
	SupportsTools      bool      // supports tool/function calling
}

// RouteRequest carries routing context through the Router interface.
// Includes identity fields so routers can delegate authorization filtering.
type RouteRequest struct {
	Principal   Principal  // authenticated principal
	WorkspaceID *uuid.UUID // workspace context (nil for stateless)
	Model       string     // logical model in provider/model format
}

// SplitModelID parses a composite model ID into provider and model parts.
// Splits on the FIRST slash only (Gemini IDs contain internal slashes).
// Returns ("", model) for unqualified IDs.
func SplitModelID(modelID string) (provider, model string) {
	for i := 0; i < len(modelID); i++ {
		if modelID[i] == '/' {
			return modelID[:i], modelID[i+1:]
		}
	}
	return "", modelID
}
