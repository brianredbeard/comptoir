package runtime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandleCapabilities(t *testing.T) {
	t.Run("returns STANDARD capabilities", func(t *testing.T) {
		caps := GetCapabilities(ModeStandard)
		handler := NewCapabilitiesHandler(ModeStandard, caps)

		req := httptest.NewRequest("GET", "/api/v1/capabilities", nil)
		w := httptest.NewRecorder()

		handler(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "application/json", w.Header().Get("Content-Type"))

		var response Capabilities
		err := json.NewDecoder(w.Body).Decode(&response)
		require.NoError(t, err)

		assert.True(t, response.Conversations)
		assert.True(t, response.Collaboration)
		assert.True(t, response.Admin)
	})

	t.Run("serializes the exact capability set it was given", func(t *testing.T) {
		// A partial set must round-trip verbatim: the handler serializes the
		// caps passed to it, not a set recomputed from mode.
		caps := Capabilities{Conversations: true, Prompts: true}
		handler := NewCapabilitiesHandler(ModeScaled, caps)

		req := httptest.NewRequest("GET", "/api/v1/capabilities", nil)
		w := httptest.NewRecorder()
		handler(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var response Capabilities
		require.NoError(t, json.NewDecoder(w.Body).Decode(&response))
		assert.Equal(t, caps, response)
		assert.False(t, response.Admin)
		assert.False(t, response.RAG)
	})
}
