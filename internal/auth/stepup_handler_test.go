package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateReturnTo(t *testing.T) {
	ok := []string{"/admin", "/api/v1/x?y=1", "/"}
	for _, p := range ok {
		got, err := validateReturnTo(p)
		require.NoError(t, err, p)
		assert.Equal(t, p, got)
	}

	// Reject absolute URLs, schemes, protocol-relative, backslashes, and encoded bypasses
	bad := []string{
		"http://evil.com",     // scheme
		"//evil.com",          // protocol-relative
		"https://x/y",         // scheme
		"javascript:alert(1)", // scheme
		"/\\evil.com",         // backslash after slash
		"\\\\evil.com",        // double backslash
		"/%2f%2fevil.com",     // percent-encoded //evil.com
		"/%5Cevil.com",        // percent-encoded backslash
	}
	for _, p := range bad {
		_, err := validateReturnTo(p)
		assert.Error(t, err, p)
	}

	// Empty defaults to "/"
	got, err := validateReturnTo("")
	require.NoError(t, err)
	assert.Equal(t, "/", got)
}

func TestHandleStepUp_Unauthenticated(t *testing.T) {
	h := &Handler{}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/auth/step-up", nil)
	// No principal in context
	r = r.WithContext(context.Background())

	h.HandleStepUp(w, r)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

type fakeStepUpStore struct {
	beginCalled bool
	beginArgs   struct {
		state       string
		sessionID   string
		expectedSub string
		returnTo    string
		ttl         time.Duration
	}
	completeCalled bool
}

func (f *fakeStepUpStore) Begin(ctx context.Context, state, sessionID, expectedSub, returnTo string, ttl time.Duration) error {
	f.beginCalled = true
	f.beginArgs.state = state
	f.beginArgs.sessionID = sessionID
	f.beginArgs.expectedSub = expectedSub
	f.beginArgs.returnTo = returnTo
	f.beginArgs.ttl = ttl
	return nil
}

func (f *fakeStepUpStore) Complete(ctx context.Context, state, freshSub string, authTime time.Time, acr string) (string, error) {
	f.completeCalled = true
	return "", ErrStepUpInvalid
}

func TestHandleStepUp_Redirects(t *testing.T) {
	h := &Handler{
		oidc:        &OIDCProvider{}, // minimal to avoid nil deref
		stepUpStore: &fakeStepUpStore{},
	}

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/auth/step-up?return_to=/admin", nil)

	// Create context with session principal and step-up session
	ctx := context.Background()
	ctx = WithPrincipal(ctx, &PrincipalContext{
		PrincipalType: PrincipalUser,
		PrincipalID:   "test-user",
		AuthMethod:    AuthMethodSession,
	})
	ctx = WithStepUpSession(ctx, &StepUpSession{
		ID:       "sess-123",
		UserSub:  "sub-456",
		Acr:      "password",
		AuthTime: time.Now(),
	})
	r = r.WithContext(ctx)

	h.HandleStepUp(w, r)

	assert.Equal(t, http.StatusFound, w.Code)
	location := w.Header().Get("Location")
	assert.NotEmpty(t, location)
	assert.Contains(t, location, "max_age=0")
	assert.Contains(t, location, "prompt=login")

	store := h.stepUpStore.(*fakeStepUpStore)
	assert.True(t, store.beginCalled)
	assert.Equal(t, "sess-123", store.beginArgs.sessionID)
	assert.Equal(t, "sub-456", store.beginArgs.expectedSub)
	assert.Equal(t, "/admin", store.beginArgs.returnTo)
}

type fakeStepUpStoreDispatch struct {
	completeCalled bool
	completeReturn string
	completeErr    error
}

func (f *fakeStepUpStoreDispatch) Begin(ctx context.Context, state, sessionID, expectedSub, returnTo string, ttl time.Duration) error {
	return nil
}

func (f *fakeStepUpStoreDispatch) Complete(ctx context.Context, state, freshSub string, authTime time.Time, acr string) (string, error) {
	f.completeCalled = true
	return f.completeReturn, f.completeErr
}

// TestCallbackDispatch_StepUpMissingCode verifies that a step-up callback with
// no code param returns 400 MISSING_CODE. This tests the dispatch routing without
// requiring OIDC exchange mocking: a non-login-state callback (no matching
// oauth_state cookie) + stepUpStore != nil takes the step-up path, which validates
// the code parameter before touching h.oidc.
func TestCallbackDispatch_StepUpMissingCode(t *testing.T) {
	h := &Handler{
		oidc:        &OIDCProvider{},
		stepUpStore: &fakeStepUpStoreDispatch{},
	}

	w := httptest.NewRecorder()
	// Request with state but NO code param, and NO oauth_state cookie
	// (so it's not a login callback)
	r := httptest.NewRequest("GET", "/auth/callback?state=step-up-state-123", nil)

	h.HandleCallback(w, r)

	// Should return 400 MISSING_CODE because code parameter is missing
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "MISSING_CODE")
}

// TestCallbackDispatch_StepUpNilOIDC verifies that a step-up callback with
// h.oidc == nil returns 400 INVALID_STATE (guards against nil-deref panic in dev mode).
// This simulates non-OIDC/dev mode where stepUpStore is configured but oidc is nil.
func TestCallbackDispatch_StepUpNilOIDC(t *testing.T) {
	h := &Handler{
		oidc:        nil, // dev/non-OIDC mode
		stepUpStore: &fakeStepUpStoreDispatch{},
	}

	w := httptest.NewRecorder()
	// Request with state and code, but NO oauth_state cookie (so it's not a login callback)
	r := httptest.NewRequest("GET", "/auth/callback?state=step-up-state-123&code=code-xyz", nil)

	h.HandleCallback(w, r)

	// Should return 400 INVALID_STATE (the guard in handleStepUpCallback)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "INVALID_STATE")
}

// TestStepUpAuthTimeValid verifies the freshness validation helper with clock skew tolerance.
func TestStepUpAuthTimeValid(t *testing.T) {
	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	window := 5 * time.Minute

	t.Run("zero authTime rejected", func(t *testing.T) {
		ok := stepUpAuthTimeValid(time.Time{}, now, window)
		assert.False(t, ok)
	})

	t.Run("slightly future (within 60s skew) accepted", func(t *testing.T) {
		// authTime 30s in the future should be within the 60s skew tolerance
		future := now.Add(30 * time.Second)
		ok := stepUpAuthTimeValid(future, now, window)
		assert.True(t, ok)
	})

	t.Run("far future (> 60s skew) rejected", func(t *testing.T) {
		// authTime 90s in the future exceeds the 60s skew tolerance
		farFuture := now.Add(90 * time.Second)
		ok := stepUpAuthTimeValid(farFuture, now, window)
		assert.False(t, ok)
	})

	t.Run("fresh authTime accepted", func(t *testing.T) {
		fresh := now.Add(-1 * time.Minute)
		ok := stepUpAuthTimeValid(fresh, now, window)
		assert.True(t, ok)
	})

	t.Run("stale authTime rejected", func(t *testing.T) {
		stale := now.Add(-6 * time.Minute)
		ok := stepUpAuthTimeValid(stale, now, window)
		assert.False(t, ok)
	})

	t.Run("boundary: exactly at window", func(t *testing.T) {
		boundary := now.Add(-5 * time.Minute)
		ok := stepUpAuthTimeValid(boundary, now, window)
		assert.True(t, ok)
	})

	t.Run("boundary: just past window", func(t *testing.T) {
		past := now.Add(-5*time.Minute - 1*time.Second)
		ok := stepUpAuthTimeValid(past, now, window)
		assert.False(t, ok)
	})
}
