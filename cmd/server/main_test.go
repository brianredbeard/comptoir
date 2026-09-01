package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHealthzEndpoint(t *testing.T) {
	r := chi.NewRouter()
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	req := httptest.NewRequest("GET", "/healthz", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]string
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	require.NoError(t, err)
	assert.Equal(t, "ok", resp["status"])
}

func TestReadyzEndpoint_Healthy(t *testing.T) {
	r := chi.NewRouter()
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"status": map[string]string{
				"db": "ok",
			},
		})
	})

	req := httptest.NewRequest("GET", "/readyz", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestReadyzEndpoint_Unhealthy(t *testing.T) {
	r := chi.NewRouter()
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, http.StatusServiceUnavailable, map[string]interface{}{
			"status": map[string]string{
				"db": "error",
			},
		})
	})

	req := httptest.NewRequest("GET", "/readyz", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}

// Phase 2b-4: unregistered routes DENY by default (fail closed); only the exact
// value "log" opts into log-and-allow.
func TestEnforceUnregistered_DenyByDefault(t *testing.T) {
	cases := map[string]bool{
		"":     true,  // unset → deny
		"deny": true,  // explicit deny
		"DENY": true,  // any non-"log" value → deny (fail closed)
		"warn": true,  // typo → deny, not silently allowed
		"log":  false, // the only opt-out
	}
	for in, want := range cases {
		assert.Equalf(t, want, enforceUnregistered(in), "enforceUnregistered(%q)", in)
	}
}
