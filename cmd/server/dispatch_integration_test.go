package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/authz/routeauthz"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
// unauthenticated request. When stepUpSession is non-nil, it is injected into
// the context for step-up checks.
func injectActor(principal *auth.PrincipalContext, user *models.User, stepUpSession *auth.StepUpSession) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			if principal != nil {
				ctx = auth.WithPrincipal(ctx, principal)
			}
			if user != nil {
				ctx = auth.WithUser(ctx, user)
			}
			if stepUpSession != nil {
				ctx = auth.WithStepUpSession(ctx, stepUpSession)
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
		StepUpMaxAge:   5 * time.Minute,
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
		h := buildDispatchHandler(t, injectActor(admin, adminUser, nil), dispatchFakeChecker{allow: true})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newReq())
		// The dispatcher (PlatformAdmin) and the surviving AdminOnly both pass; the
		// nil-store handler then errors — proving the request was NOT gated away.
		assert.NotEqual(t, http.StatusUnauthorized, w.Code)
		assert.NotEqual(t, http.StatusForbidden, w.Code)
	})

	t.Run("non-admin principal + denying checker is 403", func(t *testing.T) {
		h := buildDispatchHandler(t, injectActor(nonAdmin, plainUser, nil), dispatchFakeChecker{allow: false})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newReq())
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("unauthenticated is 401", func(t *testing.T) {
		h := buildDispatchHandler(t, injectActor(nil, nil, nil), dispatchFakeChecker{allow: false})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newReq())
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})
}

func TestDispatchIntegration_PermissionDenied404(t *testing.T) {
	uid := uuid.New()
	user := &auth.PrincipalContext{PrincipalType: auth.PrincipalUser, UserID: &uid, AuthMethod: auth.AuthMethodSession}
	h := buildDispatchHandler(t, injectActor(user, &models.User{ID: uid}, nil), dispatchFakeChecker{allow: false})

	// DELETE /conversations/{id} is Permission(conversation, manage); a denied
	// checker yields 404-on-deny, enforced pre-handler by the dispatcher.
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/conversations/"+uuid.New().String(), nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

// capturingChecker records every Check request so a test can assert the exact
// (ResourceType, Permission) the dispatcher issues for a route.
type capturingChecker struct {
	allow    bool
	requests []rebac.CheckRequest
}

func (c *capturingChecker) Check(_ context.Context, req rebac.CheckRequest) (bool, error) {
	c.requests = append(c.requests, req)
	return c.allow, nil
}
func (c *capturingChecker) CheckBulk(context.Context, []rebac.CheckRequest) ([]bool, error) {
	return nil, nil
}
func (c *capturingChecker) LookupResources(context.Context, rebac.LookupRequest) (*rebac.LookupResult, error) {
	return nil, nil
}
func (c *capturingChecker) LookupSubjects(context.Context, rebac.LookupRequest) ([]string, error) {
	return nil, nil
}
func (c *capturingChecker) WriteRelationships(context.Context, []rebac.RelationshipUpdate) error {
	return nil
}
func (c *capturingChecker) ReadRelationships(context.Context, rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

// TM-014 regression: /api/v1/shared/{token} serves "authenticated"-visibility
// links, so it MUST require a principal — an anonymous request is 401, never a
// bypass to the conversation.
func TestDispatchIntegration_SharedTokenRequiresAuth(t *testing.T) {
	h := buildDispatchHandler(t, injectActor(nil, nil, nil), dispatchFakeChecker{allow: true})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/shared/some-token", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

// The conversation schema defines only manage/edit/view (no "read"); assert the
// dispatcher issues the exact, schema-valid permission for conversation
// Permission routes so a bogus perm (which SpiceDB rejects → spurious 404) can't
// regress in.
func TestDispatchIntegration_ConversationPermissionNames(t *testing.T) {
	validConvPerms := map[string]bool{"view": true, "edit": true, "manage": true}
	uid := uuid.New()
	principal := &auth.PrincipalContext{PrincipalType: auth.PrincipalUser, UserID: &uid, AuthMethod: auth.AuthMethodSession}

	cases := []struct {
		method, path, wantPerm string
	}{
		{http.MethodGet, "/api/v1/conversations/" + uuid.New().String() + "/export", "view"},
		{http.MethodGet, "/api/v1/conversations/" + uuid.New().String() + "/shares", "view"},
		{http.MethodGet, "/api/v1/conversations/" + uuid.New().String(), "view"},
		{http.MethodDelete, "/api/v1/conversations/" + uuid.New().String(), "manage"},
	}
	for _, tc := range cases {
		r := chi.NewRouter()
		r.Use(middleware.Recoverer)
		buildRouter(r, maximalRouterDeps(t))
		checker := &capturingChecker{allow: false} // deny so no nil-store handler runs
		h := routeauthz.New(routeauthz.Config{
			Mux: r, Matcher: r, Registry: buildRegistry(),
			AuthMiddleware: injectActor(principal, nil, nil), Checker: checker,
		})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))

		var convReq *rebac.CheckRequest
		for i := range checker.requests {
			if checker.requests[i].ResourceType == "conversation" {
				convReq = &checker.requests[i]
				break
			}
		}
		if assert.NotNilf(t, convReq, "%s %s: expected a conversation Check", tc.method, tc.path) {
			assert.Equalf(t, tc.wantPerm, convReq.Permission, "%s %s: wrong permission", tc.method, tc.path)
			assert.Truef(t, validConvPerms[convReq.Permission], "%s %s: permission %q not in schema", tc.method, tc.path, convReq.Permission)
		}
	}
}

func TestDispatchIntegration_UnregisteredToggle(t *testing.T) {
	newHandler := func(enforce bool) http.Handler {
		m := chi.NewRouter()
		m.Get("/orphan", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
		return routeauthz.New(routeauthz.Config{
			Mux:                 m,
			Matcher:             m,
			Registry:            routeauthz.NewRegistry(), // no policy for /orphan
			AuthMiddleware:      injectActor(nil, nil, nil),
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

func TestDispatchIntegration_StepUp(t *testing.T) {
	adminUID := uuid.New()
	admin := &auth.PrincipalContext{PrincipalType: auth.PrincipalUser, UserID: &adminUID, AuthMethod: auth.AuthMethodSession}
	adminUser := &models.User{ID: adminUID, Groups: []string{"platform-admins"}}

	patPrincipal := &auth.PrincipalContext{PrincipalType: auth.PrincipalUser, AuthMethod: auth.AuthMethodPAT}

	newReq := func() *http.Request {
		return httptest.NewRequest(http.MethodPost, "/api/v1/admin/providers", nil)
	}

	t.Run("platform-admin + fresh StepUpSession → not 401/403", func(t *testing.T) {
		// TM-033: the gate is StepUpAt (a completed step-up), NOT login AuthTime.
		freshSession := &auth.StepUpSession{StepUpAt: time.Now()}
		h := buildDispatchHandler(t, injectActor(admin, adminUser, freshSession), dispatchFakeChecker{allow: true})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newReq())
		// Should reach the handler (nil-store panic → 500), not be blocked by step-up
		assert.NotEqual(t, http.StatusUnauthorized, w.Code)
		assert.NotEqual(t, http.StatusForbidden, w.Code)
	})

	t.Run("platform-admin + stale StepUpSession → 401 STEP_UP_REQUIRED", func(t *testing.T) {
		staleSession := &auth.StepUpSession{StepUpAt: time.Now().Add(-10 * time.Minute)}
		h := buildDispatchHandler(t, injectActor(admin, adminUser, staleSession), dispatchFakeChecker{allow: true})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newReq())
		require.Equal(t, http.StatusUnauthorized, w.Code)
		// Check response contains step_up_url
		var respBody map[string]any
		require.NoError(t, json.NewDecoder(w.Body).Decode(&respBody))
		require.Contains(t, respBody, "error")
		errObj := respBody["error"].(map[string]any)
		require.Equal(t, "STEP_UP_REQUIRED", errObj["code"])
		require.Contains(t, errObj, "step_up_url")
	})

	t.Run("platform-admin + fresh login only (AuthTime, zero StepUpAt) → 401 (TM-033)", func(t *testing.T) {
		// An ordinary recent login must NOT satisfy step-up; only a completed
		// step-up (StepUpAt) does. This is the core TM-033 fix.
		loginOnly := &auth.StepUpSession{AuthTime: time.Now()}
		h := buildDispatchHandler(t, injectActor(admin, adminUser, loginOnly), dispatchFakeChecker{allow: true})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newReq())
		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("session principal + no StepUpSession → 403", func(t *testing.T) {
		sessionPrincipal := &auth.PrincipalContext{PrincipalType: auth.PrincipalUser, UserID: &adminUID, AuthMethod: auth.AuthMethodSession}
		h := buildDispatchHandler(t, injectActor(sessionPrincipal, adminUser, nil), dispatchFakeChecker{allow: true})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newReq())
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("PAT principal (even with allow) → 403 STEP_UP_UNSUPPORTED", func(t *testing.T) {
		h := buildDispatchHandler(t, injectActor(patPrincipal, nil, nil), dispatchFakeChecker{allow: true})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newReq())
		require.Equal(t, http.StatusForbidden, w.Code)
		// For PAT step-up denial without Detail, it goes through the default renderer (api.WriteError)
		// which doesn't expose error codes in a parseable way, so just verify the status
	})
}
