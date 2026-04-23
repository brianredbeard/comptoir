package runtime

import (
	"encoding/json"
	"net/http"
)

// NewCapabilitiesHandler creates an HTTP handler that returns runtime capabilities
func NewCapabilitiesHandler(mode string, caps Capabilities) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(caps)
	}
}
