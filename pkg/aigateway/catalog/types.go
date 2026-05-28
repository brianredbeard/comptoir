package catalog

import "github.com/google/uuid"

// LogicalModel represents a model identity independent of provider routing.
// Examples: gpt-4o, claude-3-5-sonnet, gemini-2.5-flash
// This is what the model fundamentally is, not where/how it's accessed.
type LogicalModel struct {
	ID          string // logical model ID (e.g., "gpt-4o")
	Vendor      string // vendor name (e.g., "openai", "anthropic", "google")
	DisplayName string // human-readable name
}

// Offering represents a billable route to a specific model through a specific provider.
// Examples: openai/gpt-4o, azure-openai/gpt-4o, gemini/models/gemini-2.5-flash
// This is where/how a logical model is accessed, including pricing and capabilities.
type Offering struct {
	ID              string // offering ID (e.g., "off-1")
	ProviderName    string // provider account name (e.g., "openai", "azure-openai")
	UpstreamModelID string // model ID as the provider sees it (e.g., "gpt-4o", "models/gemini-2.5-flash")
	LogicalModelID  string // logical model this offering serves (e.g., "gpt-4o")
	DisplayName     string // display name for UI
}

// CompositeID returns the provider/model format used by the router.
func (o *Offering) CompositeID() string {
	return o.ProviderName + "/" + o.UpstreamModelID
}

// Alias represents a client-facing compatibility name that resolves to an offering or logical model.
// Examples: "gpt-4o" → logical model, "gpt-4-openai" → specific offering
// Supports workspace-scoped aliases that shadow global aliases.
type Alias struct {
	Name           string     // the alias (e.g., "gpt-4o", "gpt-4-openai")
	OfferingID     string     // direct offering ID (mutually exclusive with LogicalModelID)
	LogicalModelID string     // logical model ID (mutually exclusive with OfferingID)
	WorkspaceID    *uuid.UUID // workspace scope (nil for global aliases)
}
