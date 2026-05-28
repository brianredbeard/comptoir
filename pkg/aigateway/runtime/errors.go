package runtime

import (
	"context"
	"errors"
	"fmt"
	"net"

	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// ProviderError wraps a provider execution error with HTTP status context.
type ProviderError struct {
	Err        error
	StatusCode int // upstream HTTP status (0 if unknown)
}

func (e *ProviderError) Error() string {
	if e.StatusCode > 0 {
		return fmt.Sprintf("provider error (HTTP %d): %s", e.StatusCode, e.Err)
	}
	return fmt.Sprintf("provider error: %s", e.Err)
}

func (e *ProviderError) Unwrap() error {
	return e.Err
}

// ClassifyError determines whether a provider error is retryable.
// Checks ProviderError for HTTP status, then Go net errors, then defaults to non-retryable.
func ClassifyError(err error) ErrorClass {
	// Check for ProviderError with HTTP status
	var pe *ProviderError
	if errors.As(err, &pe) && pe.StatusCode > 0 {
		return classifyHTTPStatus(pe.StatusCode)
	}

	// Check for context errors
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrorClassRetryable
	}
	if errors.Is(err, context.Canceled) {
		return ErrorClassNonRetryable
	}

	// Check for Go net errors (timeout, connection refused, etc.)
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return ErrorClassRetryable
	}

	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return ErrorClassRetryable
	}

	// Unknown errors default to non-retryable (safe default)
	return ErrorClassNonRetryable
}

func classifyHTTPStatus(status int) ErrorClass {
	switch {
	case status == 429:
		return ErrorClassRetryable
	case status >= 500 && status <= 504:
		return ErrorClassRetryable
	default:
		return ErrorClassNonRetryable
	}
}

// ErrorClassString converts ErrorClass to a string for RouteAttempt.ErrorClass field (Phase 8B).
func ErrorClassString(ec ErrorClass) string {
	switch ec {
	case ErrorClassRetryable:
		return "retryable"
	case ErrorClassNonRetryable:
		return "non_retryable"
	case ErrorClassFallback:
		return "fallback"
	default:
		return ""
	}
}

// FilteredRouteError wraps a routing error with the filter trace when all candidates are removed (Phase 8B).
// Returned by router, consumed by runtime to build RouteOutcome for the all-filtered-out path.
type FilteredRouteError struct {
	Err                error
	FilteredCandidates []core.FilteredCandidate
}

func (e *FilteredRouteError) Error() string {
	return e.Err.Error()
}

func (e *FilteredRouteError) Unwrap() error {
	return e.Err
}
