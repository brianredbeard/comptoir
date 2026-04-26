package openai

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// WriteError writes an OpenAI-format error response.
func WriteError(w http.ResponseWriter, status int, message string) {
	errType := StatusToErrorType(status)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(Error{
		Error: ErrorDetail{
			Message: message,
			Type:    errType,
			Param:   nil,
			Code:    nil,
		},
	}); err != nil {
		slog.Error("encode error response", "error", err)
	}
}

// StatusToErrorType maps HTTP status codes to OpenAI error types.
func StatusToErrorType(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "invalid_request_error"
	case http.StatusUnauthorized:
		return "authentication_error"
	case http.StatusForbidden:
		return "permission_denied"
	case http.StatusPaymentRequired, http.StatusFailedDependency:
		return "invalid_request_error"
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable:
		return "server_error"
	default:
		return "server_error"
	}
}
