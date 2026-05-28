package runtime

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
)

func TestClassifyError_HTTPStatus(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		expected ErrorClass
	}{
		{"429 rate limit", 429, ErrorClassRetryable},
		{"500 server error", 500, ErrorClassRetryable},
		{"502 bad gateway", 502, ErrorClassRetryable},
		{"503 service unavailable", 503, ErrorClassRetryable},
		{"504 timeout", 504, ErrorClassRetryable},
		{"400 bad request", 400, ErrorClassNonRetryable},
		{"401 unauthorized", 401, ErrorClassNonRetryable},
		{"403 forbidden", 403, ErrorClassNonRetryable},
		{"404 not found", 404, ErrorClassNonRetryable},
		{"422 unprocessable", 422, ErrorClassNonRetryable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := &ProviderError{Err: errors.New("test"), StatusCode: tt.status}
			class := ClassifyError(err)
			if class != tt.expected {
				t.Errorf("status %d: got %v, want %v", tt.status, class, tt.expected)
			}
		})
	}
}

func TestClassifyError_WrappedProviderError(t *testing.T) {
	inner := &ProviderError{Err: errors.New("upstream error"), StatusCode: 429}
	wrapped := fmt.Errorf("execute: %w", inner)

	class := ClassifyError(wrapped)
	if class != ErrorClassRetryable {
		t.Errorf("wrapped 429 should be retryable, got %v", class)
	}
}

func TestClassifyError_GoNetErrors(t *testing.T) {
	// Timeout
	timeoutErr := &net.OpError{Op: "read", Err: &timeoutError{}}
	class := ClassifyError(timeoutErr)
	if class != ErrorClassRetryable {
		t.Errorf("timeout should be retryable, got %v", class)
	}

	// Context deadline exceeded
	class = ClassifyError(context.DeadlineExceeded)
	if class != ErrorClassRetryable {
		t.Errorf("deadline exceeded should be retryable, got %v", class)
	}

	// Context canceled
	class = ClassifyError(context.Canceled)
	if class != ErrorClassNonRetryable {
		t.Errorf("context canceled should be non-retryable, got %v", class)
	}
}

func TestClassifyError_UnknownError(t *testing.T) {
	class := ClassifyError(errors.New("something unexpected"))
	if class != ErrorClassNonRetryable {
		t.Errorf("unknown error should be non-retryable, got %v", class)
	}
}

func TestProviderError_Unwrap(t *testing.T) {
	inner := errors.New("underlying")
	pe := &ProviderError{Err: inner, StatusCode: 500}
	if !errors.Is(pe, inner) {
		t.Error("ProviderError should unwrap to inner error")
	}
}

// timeoutError implements net.Error with Timeout() = true
type timeoutError struct{}

func (e *timeoutError) Error() string   { return "timeout" }
func (e *timeoutError) Timeout() bool   { return true }
func (e *timeoutError) Temporary() bool { return true }
