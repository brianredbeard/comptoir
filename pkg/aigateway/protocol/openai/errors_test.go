package openai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWriteError(t *testing.T) {
	cases := []struct {
		status       int
		message      string
		expectedType string
	}{
		{http.StatusBadRequest, "model is required", "invalid_request_error"},
		{http.StatusUnauthorized, "not authenticated", "authentication_error"},
		{http.StatusPaymentRequired, "budget exceeded", "invalid_request_error"},
		{http.StatusFailedDependency, "model not priced", "invalid_request_error"},
		{http.StatusInternalServerError, "internal error", "server_error"},
		{http.StatusBadGateway, "provider failed", "server_error"},
		{http.StatusServiceUnavailable, "service unavailable", "server_error"},
	}

	for _, tc := range cases {
		t.Run(tc.message, func(t *testing.T) {
			w := httptest.NewRecorder()
			WriteError(w, tc.status, tc.message)

			if w.Code != tc.status {
				t.Errorf("status: got %d, want %d", w.Code, tc.status)
			}

			if ct := w.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type: got %q, want application/json", ct)
			}

			var errResp Error
			if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
				t.Fatalf("decode: %v", err)
			}

			if errResp.Error.Message != tc.message {
				t.Errorf("message: got %q, want %q", errResp.Error.Message, tc.message)
			}
			if errResp.Error.Type != tc.expectedType {
				t.Errorf("type: got %q, want %q", errResp.Error.Type, tc.expectedType)
			}
			if errResp.Error.Param != nil {
				t.Errorf("param: got %v, want nil", errResp.Error.Param)
			}
			if errResp.Error.Code != nil {
				t.Errorf("code: got %v, want nil", errResp.Error.Code)
			}
		})
	}
}

func TestStatusToErrorType(t *testing.T) {
	cases := []struct {
		status       int
		expectedType string
	}{
		{http.StatusBadRequest, "invalid_request_error"},
		{http.StatusUnauthorized, "authentication_error"},
		{http.StatusPaymentRequired, "invalid_request_error"},
		{http.StatusFailedDependency, "invalid_request_error"},
		{http.StatusInternalServerError, "server_error"},
		{http.StatusBadGateway, "server_error"},
		{http.StatusServiceUnavailable, "server_error"},
		{http.StatusNotFound, "server_error"}, // Unmapped status → default
	}

	for _, tc := range cases {
		got := StatusToErrorType(tc.status)
		if got != tc.expectedType {
			t.Errorf("StatusToErrorType(%d): got %q, want %q", tc.status, got, tc.expectedType)
		}
	}
}
