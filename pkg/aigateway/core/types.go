package core

import (
	"time"

	"github.com/google/uuid"
)

// Well-known gateway endpoint resource IDs for SpiceDB authorization.
// Single source of truth — imported by handlers and bootstrap.
var (
	EndpointChatCompletions = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	EndpointResponses       = uuid.MustParse("00000000-0000-0000-0000-000000000002")
	EndpointModelList       = uuid.MustParse("00000000-0000-0000-0000-000000000003")
	EndpointModelDetail     = uuid.MustParse("00000000-0000-0000-0000-000000000004")
)

// AllEndpointIDs returns all well-known endpoint UUIDs for bootstrap seeding.
func AllEndpointIDs() []uuid.UUID {
	return []uuid.UUID{EndpointChatCompletions, EndpointResponses, EndpointModelList, EndpointModelDetail}
}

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

// RequestMode identifies the gateway request execution context.
type RequestMode string

const (
	ModeWorkspaceScoped RequestMode = "workspace_scoped"
	ModeUserPersonal    RequestMode = "user_personal"
	ModeServiceAccount  RequestMode = "service_account"
)

// Principal represents the authenticated actor at the gateway boundary.
// Mirrors internal/auth.PrincipalContext for service-account and ReBAC support.
type Principal struct {
	ID          uuid.UUID   // user ID or service account ID
	SubjectType SubjectType // "user" | "service_account"
	AuthMethod  AuthMethod  // how the principal authenticated
	Scopes      []string    // PAT scopes (nil for session/OIDC)
}

// GatewayContext captures request-level gateway execution context.
// Used to thread endpoint identity, workspace binding, and integration key
// context through the policy pipeline without changing core interfaces.
type GatewayContext struct {
	RequestMode      RequestMode // workspace_scoped | user_personal | service_account
	EndpointID       *uuid.UUID  // gateway_endpoint resource ID (nil for backward compat)
	WorkspaceID      *uuid.UUID  // workspace ID (duplicates RouteRequest.WorkspaceID for convenience)
	IntegrationKeyID *uuid.UUID  // integration key ID (nil if not bound to a key)
	ChargebackTags   []string    // Phase 8: supplemental cost attribution tags from X-Chargeback-Tags header
}

// BudgetResult contains budget enforcement results.
// Expanded in Phase 8 for multi-scope budget enforcement.
type BudgetResult struct {
	Exceeded      bool          // true if ANY budget is exhausted (backward compat)
	ExceededScope string        // which scope was exceeded: "user", "workspace", "service_account", "integration_key", "provider", "deployment", "" (empty when no budget exceeded)
	Warning       string        // warning message when approaching limit (e.g., "80% used")
	ScopeResults  []ScopeResult // per-scope breakdown (nil when multi-scope disabled)
}

// ScopeResult contains budget state for a single scope.
// Used for multi-scope budget breakdown in BudgetResult.ScopeResults.
type ScopeResult struct {
	ScopeType    string  // "user", "workspace", "service_account", "integration_key", "provider", "deployment"
	ScopeID      string  // UUID string of the scope entity
	LimitUSD     float64 // budget limit in USD
	CurrentSpend float64 // current period spend in USD
	Exceeded     bool    // true if spend >= limit
	Warning      string  // warning message when approaching limit (empty when not warning)
}

// UsageEvent contains token usage data for recording.
type UsageEvent struct {
	UserID              uuid.UUID  // user or service account ID
	WorkspaceID         *uuid.UUID // workspace ID (nil for stateless completions)
	ProviderName        string     // provider name (e.g., "gemini", "ramalama") — legacy field
	ModelID             string     // model ID as seen by the provider — legacy field
	ProviderOfferingID  *uuid.UUID // provider_models.id (specific model offering) — nil for passthrough
	ModelFamilyID       *uuid.UUID // model_families.id (model family) — nil for passthrough
	ConversationID      uuid.UUID  // conversation ID (uuid.Nil for stateless)
	MessageID           uuid.UUID  // message ID (uuid.Nil for stateless)
	InputTokens         int        // prompt tokens
	OutputTokens        int        // completion tokens
	// Phase 8B: routing metadata (informational, persisted in route_metadata JSONB for user principals)
	DeploymentID        string     // deployment UUID that served the request
	FallbackUsed        bool       // whether fallback was used
	RetryCount          int        // total non-skipped attempts - 1
	Degraded            bool       // whether the serving deployment was in a degraded health state
	// Phase 8: budget and chargeback (Task 3, Task 5)
	IntegrationKeyID    *uuid.UUID // integration key ID (nil if not bound to a key) — from GatewayContext
	ChargebackTags      []string   // supplemental cost attribution tags from X-Chargeback-Tags header — from GatewayContext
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
	ProviderID         uuid.UUID // model_providers.id (provider UUID) — Phase 8: for budget lookups by provider
	ProviderName       string    // provider name (from model_providers.name)
	ProviderType       string    // provider type (from model_providers.type)
	ModelID            string    // upstream model name (e.g., "models/gemini-2.5-flash"), NOT composite provider/model format
	DisplayName        string    // display name for UI
	Enabled            bool      // is_enabled flag
	CostPerInputToken  float64   // cost per input token
	CostPerOutputToken float64   // cost per output token
	SupportsTools      bool      // supports tool/function calling
}

// ResolvedModel contains the result of catalog identity resolution.
// After alias resolution, every request carries this typed identity.
// Downstream consumers (router, policy, usage) read from these fields instead of parsing raw strings.
type ResolvedModel struct {
	RawInput          string     // original client model string (e.g., "gpt-4o", "openai/gpt-4o")
	OfferingID        *uuid.UUID // provider_models.id (nil for passthrough)
	FamilyID          *uuid.UUID // model_families.id (nil for passthrough)
	ProviderName      string     // resolved provider name (e.g., "openai")
	UpstreamModelID   string     // resolved upstream model ID (e.g., "gpt-4o", "models/gemini-2.5-flash")
	CompatibilityAlias string    // alias for protocol-compatible responses
	IsPassthrough     bool       // true when no catalog match found (passthrough mode)
}

// RouteRequest carries routing context through the Router interface.
// Includes identity fields so routers can delegate authorization filtering.
type RouteRequest struct {
	Principal   Principal       // authenticated principal
	WorkspaceID *uuid.UUID      // workspace context (nil for stateless)
	Model       string          // logical model in provider/model format (deprecated, use Resolved)
	Resolved    *ResolvedModel  // resolved catalog identity (nil for legacy/test paths)
	Gateway     GatewayContext  // gateway execution context (endpoint, mode, key binding)
}

// ProviderName returns the provider name from the resolved model if available,
// falls back to SplitModelID if Resolved is nil.
func (r *RouteRequest) ProviderName() string {
	if r.Resolved != nil {
		return r.Resolved.ProviderName
	}
	provider, _ := SplitModelID(r.Model)
	return provider
}

// ModelID returns the upstream model ID from the resolved model if available,
// falls back to SplitModelID if Resolved is nil.
func (r *RouteRequest) ModelID() string {
	if r.Resolved != nil {
		return r.Resolved.UpstreamModelID
	}
	_, modelID := SplitModelID(r.Model)
	return modelID
}

// SplitModelID parses a composite model ID into provider and model parts.
// Splits on the FIRST slash only (Gemini IDs contain internal slashes).
// Returns ("", model) for unqualified IDs.
// Deprecated: Use catalog resolution (runtime.ResolveModel) instead of raw string parsing.
// Only used as fallback when resolver is unavailable (tests, legacy paths).
func SplitModelID(modelID string) (provider, model string) {
	for i := 0; i < len(modelID); i++ {
		if modelID[i] == '/' {
			return modelID[:i], modelID[i+1:]
		}
	}
	return "", modelID
}

// Capabilities represents a model's feature support.
// Fields are sourced from DB columns (no heuristics).
type Capabilities struct {
	SupportsTools    bool // supports tool/function calling (from provider_models.supports_tools)
	MaxContextTokens int  // maximum context window size (from provider_models.max_context_tokens, 0 if NULL/unknown)
}

// FilteredCandidate records a candidate deployment that was removed by a filter.
// Populated by the router's filter chain (health filter, authz filter, etc.) to surface
// "why was this deployment skipped" for Phase 8B routing metadata and telemetry.
type FilteredCandidate struct {
	DeploymentID string // deployment UUID that was filtered out
	ProviderName string // provider name
	ModelID      string // upstream model ID (from core.Deployment.ModelID)
	FilterName   string // name of the filter that removed this candidate
	Reason       string // specific reason (e.g., "unhealthy", "unauthorized", "cooldown")
}

// RouteAttempt records a single execution attempt against a deployment.
// Uses primitive fields only — core cannot import runtime (import cycle).
// The runtime execution loop populates these from runtime types.
type RouteAttempt struct {
	DeploymentID string        // deployment UUID string
	ProviderName string        // provider name
	ModelID      string        // resolved model ID
	AttemptNum   int           // 1-based attempt number within this deployment
	ErrorClass   string        // "retryable", "non_retryable", "fallback", "" (success)
	ErrorMessage string        // error detail (empty on success)
	Duration     time.Duration // wall time for this attempt
	Skipped      bool          // true if skipped without attempting (health, authz)
	SkipReason   string        // reason for skip ("unhealthy", "unauthorized", "cooldown")
}

// RouteOutcome is the complete record of how a request was routed.
// Phase 8B consumes this for routing metadata headers and telemetry.
// Self-contained in core — no references to runtime.RoutePlan or runtime.RouteDecision.
// Fields match the 8B telemetry plan's contract exactly.
type RouteOutcome struct {
	PrimaryDeploymentID string        // intended first-choice deployment
	ActualDeploymentID  string        // deployment that actually served the request
	ProviderName        string        // provider that served the request
	ResolvedModel       string        // model ID as provider sees it
	FallbackUsed        bool          // true if actual != primary
	RetryCount          int           // number of retry attempts (0 = first attempt succeeded)
	Degraded            bool          // true if serving deployment is in degraded health state
	FinalStatus         string        // "success", "fallback", "error"
	TotalLatency        time.Duration // total routing + execution time
	Attempts            []RouteAttempt // ordered list of all attempts (including skips)
}

// ModelDetail represents enriched model metadata for the detail endpoint.
// Used by GET /openai/v1/models/{id}, not the list endpoint.
type ModelDetail struct {
	ID           string       // composite model ID (e.g., "gemini/models/gemini-2.5-flash")
	Name         string       // display name
	Provider     string       // provider name
	ProviderType string       // provider type (e.g., "gemini", "openai")
	Capabilities Capabilities // capability metadata
	CreatedAt    int64        // creation timestamp (unix epoch)
}
