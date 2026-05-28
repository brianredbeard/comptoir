package core

import (
	"errors"
	"fmt"
)

// Sentinel errors for runtime operations.
// These are wrapped by the runtime and matched via errors.Is() by HTTP handlers for status code mapping.
var (
	// ErrUnauthorized indicates the principal is not authorized for the operation.
	// Maps to HTTP 401.
	ErrUnauthorized = errors.New("unauthorized")

	// ErrBudgetExceeded indicates the principal's budget has been exhausted.
	// Maps to HTTP 402.
	ErrBudgetExceeded = errors.New("budget exceeded")

	// ErrPricingNotConfigured indicates the requested model has no pricing configured.
	// Maps to HTTP 424.
	ErrPricingNotConfigured = errors.New("pricing not configured")

	// ErrProviderUnavailable indicates the provider execution failed.
	// Maps to HTTP 502.
	ErrProviderUnavailable = errors.New("provider unavailable")

	// ErrRouteNotFound indicates no route could be found for the model.
	// Maps to HTTP 502.
	ErrRouteNotFound = errors.New("route not found")

	// ErrNotConfigured indicates required configuration is missing (e.g., no providers configured).
	// Maps to HTTP 503.
	ErrNotConfigured = errors.New("not configured")

	// ErrModelNotFound indicates the requested model does not exist or is not enabled.
	// Maps to HTTP 404.
	ErrModelNotFound = errors.New("model not found")

	// ErrAliasAmbiguous indicates a model alias maps to multiple offerings with no default configured.
	// Maps to HTTP 422.
	ErrAliasAmbiguous = errors.New("model alias is ambiguous")

	// ErrAllFallbacksFailed indicates all deployments in the route plan failed.
	// Maps to HTTP 502.
	ErrAllFallbacksFailed = errors.New("all fallbacks failed")

	// ErrCooldownActive indicates a deployment is in cooldown and cannot serve requests.
	ErrCooldownActive = errors.New("deployment cooldown active")

	// ErrGuardrailViolation indicates a request was blocked by a guardrail rule.
	// Maps to HTTP 403. Wraps policy.ErrPolicyDenied for handler compatibility.
	ErrGuardrailViolation = errors.New("guardrail violation")
)

// AmbiguousAliasError wraps ErrAliasAmbiguous with candidate offering details for structured HTTP responses.
type AmbiguousAliasError struct {
	Alias      string
	Candidates []string // offering IDs or composite model IDs
}

func (e *AmbiguousAliasError) Error() string {
	return fmt.Sprintf("alias %q is ambiguous: %d candidates", e.Alias, len(e.Candidates))
}

func (e *AmbiguousAliasError) Unwrap() error {
	return ErrAliasAmbiguous
}
