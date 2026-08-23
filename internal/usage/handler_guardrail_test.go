package usage

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// TestRegisterRoutes_GuardrailRoutesGatedByStore proves the guardrail CRUD
// endpoints are mounted only once a guardrail store is wired in. Before this
// fix the store was never set, so the routes were permanently unmounted (dead).
func TestRegisterRoutes_GuardrailRoutesGatedByStore(t *testing.T) {
	newReq := func() *http.Request {
		return httptest.NewRequest("GET", "/admin/guardrails?workspace_id="+uuid.New().String(), nil)
	}

	// Disabled: no store → route not mounted → 404.
	hOff := NewHandler(nil)
	rOff := chi.NewRouter()
	hOff.RegisterRoutes(rOff)
	wOff := httptest.NewRecorder()
	rOff.ServeHTTP(wOff, newReq())
	if wOff.Code != http.StatusNotFound {
		t.Fatalf("guardrail route must be unmounted without a store; got %d", wOff.Code)
	}

	// Enabled: store set → route mounted (AdminOnly then rejects unauthenticated
	// with 401/403, but crucially NOT 404).
	hOn := NewHandler(nil).WithGuardrailStore(&GuardrailStore{})
	rOn := chi.NewRouter()
	hOn.RegisterRoutes(rOn)
	wOn := httptest.NewRecorder()
	rOn.ServeHTTP(wOn, newReq())
	if wOn.Code == http.StatusNotFound {
		t.Fatal("guardrail route must be mounted once a store is set")
	}
}
