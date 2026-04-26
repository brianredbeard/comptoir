package core

import "errors"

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
)
