package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteJSON(t *testing.T) {
	t.Run("writes JSON response with correct status and content-type", func(t *testing.T) {
		w := httptest.NewRecorder()
		data := map[string]string{"message": "success"}
		WriteJSON(w, http.StatusOK, data)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "application/json", w.Header().Get("Content-Type"))

		var decoded map[string]string
		err := json.NewDecoder(w.Body).Decode(&decoded)
		require.NoError(t, err)
		assert.Equal(t, "success", decoded["message"])
	})

	t.Run("handles different status codes", func(t *testing.T) {
		testCases := []struct {
			name   string
			status int
			data   any
		}{
			{"200 OK", http.StatusOK, map[string]int{"count": 5}},
			{"201 Created", http.StatusCreated, map[string]string{"id": "abc123"}},
			{"202 Accepted", http.StatusAccepted, map[string]bool{"queued": true}},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				w := httptest.NewRecorder()
				WriteJSON(w, tc.status, tc.data)

				assert.Equal(t, tc.status, w.Code)
			})
		}
	})

	t.Run("serializes complex nested structures", func(t *testing.T) {
		w := httptest.NewRecorder()
		data := map[string]any{
			"users": []map[string]any{
				{"id": "1", "name": "Alice"},
				{"id": "2", "name": "Bob"},
			},
			"total": 2,
			"metadata": map[string]string{
				"page": "1",
			},
		}
		WriteJSON(w, http.StatusOK, data)

		assert.Equal(t, http.StatusOK, w.Code)

		var decoded map[string]any
		err := json.NewDecoder(w.Body).Decode(&decoded)
		require.NoError(t, err)
		assert.Equal(t, float64(2), decoded["total"]) // JSON numbers decode as float64
	})

	t.Run("handles nil data gracefully", func(t *testing.T) {
		w := httptest.NewRecorder()
		WriteJSON(w, http.StatusNoContent, nil)

		assert.Equal(t, http.StatusNoContent, w.Code)
		assert.Equal(t, "application/json", w.Header().Get("Content-Type"))
	})
}
