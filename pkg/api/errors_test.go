package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteError(t *testing.T) {
	t.Run("writes error response with correct structure", func(t *testing.T) {
		w := httptest.NewRecorder()
		WriteError(w, http.StatusBadRequest, "INVALID_INPUT", "Email is required")

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Equal(t, "application/json", w.Header().Get("Content-Type"))

		var resp ErrorResponse
		err := json.NewDecoder(w.Body).Decode(&resp)
		require.NoError(t, err)

		assert.Equal(t, "INVALID_INPUT", resp.Error.Code)
		assert.Equal(t, "Email is required", resp.Error.Message)
		assert.Empty(t, resp.Error.TraceID) // TraceID omitted when empty
	})

	t.Run("handles different status codes", func(t *testing.T) {
		testCases := []struct {
			name       string
			statusCode int
			errCode    string
			message    string
		}{
			{"unauthorized", http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated"},
			{"forbidden", http.StatusForbidden, "FORBIDDEN", "access denied"},
			{"not found", http.StatusNotFound, "NOT_FOUND", "resource not found"},
			{"internal error", http.StatusInternalServerError, "INTERNAL", "internal server error"},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				w := httptest.NewRecorder()
				WriteError(w, tc.statusCode, tc.errCode, tc.message)

				assert.Equal(t, tc.statusCode, w.Code)

				var resp ErrorResponse
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				assert.Equal(t, tc.errCode, resp.Error.Code)
				assert.Equal(t, tc.message, resp.Error.Message)
			})
		}
	})

	t.Run("writes valid JSON even with special characters", func(t *testing.T) {
		w := httptest.NewRecorder()
		WriteError(w, http.StatusBadRequest, "PARSE_ERROR", "Invalid JSON: unexpected character '\"' at position 42")

		assert.Equal(t, http.StatusBadRequest, w.Code)

		var resp ErrorResponse
		err := json.NewDecoder(w.Body).Decode(&resp)
		require.NoError(t, err)
		assert.Contains(t, resp.Error.Message, "unexpected character")
	})
}

func TestErrorResponse_Serialization(t *testing.T) {
	t.Run("serializes with all fields", func(t *testing.T) {
		resp := ErrorResponse{
			Error: ErrorDetail{
				Code:    "TEST_ERROR",
				Message: "This is a test",
				TraceID: "trace-123",
			},
		}

		data, err := json.Marshal(resp)
		require.NoError(t, err)

		var decoded ErrorResponse
		err = json.Unmarshal(data, &decoded)
		require.NoError(t, err)

		assert.Equal(t, "TEST_ERROR", decoded.Error.Code)
		assert.Equal(t, "This is a test", decoded.Error.Message)
		assert.Equal(t, "trace-123", decoded.Error.TraceID)
	})

	t.Run("omits traceID when empty", func(t *testing.T) {
		resp := ErrorResponse{
			Error: ErrorDetail{
				Code:    "TEST",
				Message: "msg",
			},
		}

		data, err := json.Marshal(resp)
		require.NoError(t, err)

		var jsonMap map[string]interface{}
		err = json.Unmarshal(data, &jsonMap)
		require.NoError(t, err)

		errorDetail := jsonMap["error"].(map[string]interface{})
		_, hasTraceID := errorDetail["trace_id"]
		assert.False(t, hasTraceID, "trace_id should be omitted when empty")
	})
}
