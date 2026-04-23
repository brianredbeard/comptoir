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
	t.Run("returns LOCAL capabilities", func(t *testing.T) {
		caps := GetCapabilities(ModeLocal)
		handler := NewCapabilitiesHandler(ModeLocal, caps)

		req := httptest.NewRequest("GET", "/api/v1/capabilities", nil)
		w := httptest.NewRecorder()

		handler(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var response Capabilities
		err := json.NewDecoder(w.Body).Decode(&response)
		require.NoError(t, err)

		assert.True(t, response.Conversations)
		assert.True(t, response.Admin) // Provider config available in LOCAL
		assert.False(t, response.Collaboration)
	})

	t.Run("returns STANDARD capabilities", func(t *testing.T) {
		caps := GetCapabilities(ModeStandard)
		handler := NewCapabilitiesHandler(ModeStandard, caps)

		req := httptest.NewRequest("GET", "/api/v1/capabilities", nil)
		w := httptest.NewRecorder()

		handler(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var response Capabilities
		err := json.NewDecoder(w.Body).Decode(&response)
		require.NoError(t, err)

		assert.True(t, response.Conversations)
		assert.True(t, response.Collaboration)
		assert.True(t, response.Admin)
	})
}
