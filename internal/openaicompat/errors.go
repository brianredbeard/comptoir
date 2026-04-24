package openaicompat

import (
	"encoding/json"
	"net/http"
)

// OpenAIError matches OpenAI API error format.
// See: https://platform.openai.com/docs/guides/error-codes
type OpenAIError struct {
	Error OpenAIErrorDetail `json:"error"`
}

// OpenAIErrorDetail contains the error details.
type OpenAIErrorDetail struct {
	Message string  `json:"message"`
	Type    string  `json:"type"`
	Param   *string `json:"param"`
	Code    *string `json:"code"`
}

// writeOpenAIError writes an OpenAI-format error response.
func writeOpenAIError(w http.ResponseWriter, status int, message string) {
	errType := httpStatusToErrorType(status)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(OpenAIError{
		Error: OpenAIErrorDetail{
			Message: message,
			Type:    errType,
			Param:   nil,
			Code:    nil,
		},
	})
}

// httpStatusToErrorType maps HTTP status codes to OpenAI error types.
func httpStatusToErrorType(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "invalid_request_error"
	case http.StatusUnauthorized:
		return "authentication_error"
	case http.StatusPaymentRequired, http.StatusFailedDependency:
		return "invalid_request_error"
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable:
		return "server_error"
	default:
		return "server_error"
	}
}
