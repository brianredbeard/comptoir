package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/authz/routeauthz"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
)

// dispatchFakeChecker allows or denies every ReBAC check uniformly.
type dispatchFakeChecker struct{ allow bool }

func (c dispatchFakeChecker) Check(context.Context, rebac.CheckRequest) (bool, error) {
	return c.allow, nil
}
func (c dispatchFakeChecker) CheckBulk(context.Context, []rebac.CheckRequest) ([]bool, error) {
	return nil, nil
}
func (c dispatchFakeChecker) LookupResources(context.Context, rebac.LookupRequest) (*rebac.LookupResult, error) {
	return nil, nil
}
func (c dispatchFakeChecker) LookupSubjects(context.Context, rebac.LookupRequest) ([]string, error) {
	return nil, nil
}
func (c dispatchFakeChecker) WriteRelationships(context.Context, []rebac.RelationshipUpdate) error {
	return nil
}
func (c dispatchFakeChecker) ReadRelationships(context.Context, rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

// injectActor returns an AuthMiddleware that seeds the request context with the
// given principal (for the dispatcher) and user (for the AdminOnly gate that
// still runs inside handlers until Task 4). A nil principal simulates an
// unauthenticated request.
func injectActor(principal *auth.PrincipalContext, user *models.User) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			if principal != nil {
				ctx = auth.WithPrincipal(ctx, principal)
			}
			if user != nil {
				ctx = auth.WithUser(ctx, user)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// buildDispatchHandler wires the real registry + router behind the dispatcher the
// same way run() does, with a test AuthMiddleware and checker.
func buildDispatchHandler(t *testing.T, authMW func(http.Handler) http.Handler, checker rebac.Checker) http.Handler {
	t.Helper()
	r := chi.NewRouter()
	r.Use(middleware.Recoverer) // nil-store handlers panic on the allow path → 500, not a crash
	buildRouter(r, maximalRouterDeps(t))
	return routeauthz.New(routeauthz.Config{
		Mux:            r,
		Matcher:        r,
		Registry:       buildRegistry(),
		AuthMiddleware: authMW,
		Checker:        checker,
	})
}

func TestDispatchIntegration_PlatformAdmin(t *testing.T) {
	adminUID := uuid.New()
	admin := &auth.PrincipalContext{PrincipalType: auth.PrincipalUser, UserID: &adminUID, AuthMethod: auth.AuthMethodSession}
	adminUser := &models.User{ID: adminUID, Groups: []string{"platform-admins"}}

	userUID := uuid.New()
	nonAdmin := &auth.PrincipalContext{PrincipalType: auth.PrincipalUser, UserID: &userUID, AuthMethod: auth.AuthMethodSession}
	plainUser := &models.User{ID: userUID}

	newReq := func() *http.Request {
		return httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil)
	}

	t.Run("admin principal + allowing checker reaches the handler", func(t *testing.T) {
		h := buildDispatchHandler(t, injectActor(admin, adminUser), dispatchFakeChecker{allow: true})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newReq())
		// The dispatcher (PlatformAdmin) and the surviving AdminOnly both pass; the
		// nil-store handler then errors — proving the request was NOT gated away.
		assert.NotEqual(t, http.StatusUnauthorized, w.Code)
		assert.NotEqual(t, http.StatusForbidden, w.Code)
	})

	t.Run("non-admin principal + denying checker is 403", func(t *testing.T) {
		h := buildDispatchHandler(t, injectActor(nonAdmin, plainUser), dispatchFakeChecker{allow: false})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newReq())
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("unauthenticated is 401", func(t *testing.T) {
		h := buildDispatchHandler(t, injectActor(nil, nil), dispatchFakeChecker{allow: false})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newReq())
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})
}

func TestDispatchIntegration_PermissionDenied404(t *testing.T) {
	uid := uuid.New()
	user := &auth.PrincipalContext{PrincipalType: auth.PrincipalUser, UserID: &uid, AuthMethod: auth.AuthMethodSession}
	h := buildDispatchHandler(t, injectActor(user, &models.User{ID: uid}), dispatchFakeChecker{allow: false})

	// DELETE /conversations/{id} is Permission(conversation, manage); a denied
	// checker yields 404-on-deny, enforced pre-handler by the dispatcher.
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/conversations/"+uuid.New().String(), nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestDispatchIntegration_UnregisteredToggle(t *testing.T) {
	newHandler := func(enforce bool) http.Handler {
		m := chi.NewRouter()
		m.Get("/orphan", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
		return routeauthz.New(routeauthz.Config{
			Mux:                 m,
			Matcher:             m,
			Registry:            routeauthz.NewRegistry(), // no policy for /orphan
			AuthMiddleware:      injectActor(nil, nil),
			Checker:             dispatchFakeChecker{allow: true},
			EnforceUnregistered: enforce,
		})
	}

	t.Run("log mode allows an unregistered route", func(t *testing.T) {
		w := httptest.NewRecorder()
		newHandler(false).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/orphan", nil))
		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("deny mode rejects an unregistered route", func(t *testing.T) {
		w := httptest.NewRecorder()
		newHandler(true).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/orphan", nil))
		assert.Equal(t, http.StatusForbidden, w.Code)
	})
}
