package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
	"golang.org/x/oauth2"
)

// PostLoginHook is called after successful login with the user's ID and display name
type PostLoginHook func(ctx context.Context, userID uuid.UUID, displayName string)

// Handler handles authentication endpoints
type Handler struct {
	provider      Provider
	oidc          *OIDCProvider // Keep for backward compatibility during transition
	sessions      SessionStoreInterface
	users         UserStoreInterface
	groupSync     *GroupSyncer
	postLoginHook PostLoginHook
	stepUpStore   StepUpStore
	stepUpMaxAge  time.Duration // freshness window for step-up auth_time; defaults to 5m
	checker       rebac.Checker // derives effective platform-admin authority for HandleMe (TM-004)
}

// NewHandler creates a new auth handler
func NewHandler(oidc *OIDCProvider, sessions SessionStoreInterface, users *UserStore, groupSync *GroupSyncer, postLoginHook PostLoginHook) *Handler {
	var provider Provider
	if oidc != nil {
		provider = NewOIDCAuthProvider(oidc)
	}
	h := &Handler{
		provider:      provider,
		oidc:          oidc,
		sessions:      sessions,
		groupSync:     groupSync,
		postLoginHook: postLoginHook,
	}
	// Guard against a typed-nil *UserStore becoming a non-nil interface value:
	// HandleMe relies on `h.users == nil` to select the session-only response path.
	if users != nil {
		h.users = users
	}
	return h
}

// WithProvider sets the auth provider (allows runtime provider injection)
func (h *Handler) WithProvider(provider Provider) *Handler {
	h.provider = provider
	return h
}

// WithChecker sets the ReBAC checker used to derive effective platform-admin
// authority for HandleMe (TM-004). Optional; if unset, platform_admin is reported
// as false (fail-closed). Effective authority is derived from the
// platform:system#administer ReBAC relation, NOT the Keycloak platform-admins
// group claim, which a compromised issuer could forge.
func (h *Handler) WithChecker(checker rebac.Checker) *Handler {
	h.checker = checker
	return h
}

// WithStepUpStore sets the step-up store for step-up authentication
func (h *Handler) WithStepUpStore(store StepUpStore) *Handler {
	h.stepUpStore = store
	return h
}

// WithStepUpMaxAge sets the freshness window for step-up auth_time validation.
// Defaults to 5 minutes if unset.
func (h *Handler) WithStepUpMaxAge(d time.Duration) *Handler {
	h.stepUpMaxAge = d
	return h
}

// HandleLogin redirects to Keycloak authorization endpoint
func (h *Handler) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if h.oidc == nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_AUTH_MODE", "login not available in this mode")
		return
	}

	state, err := generateState()
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to generate state")
		return
	}

	// Store state in a short-lived cookie for CSRF protection. Secure is forced
	// in non-dev modes and otherwise set when the request is HTTPS (TM-026).
	http.SetCookie(w, &http.Cookie{
		Name:     "oauth_state",
		Value:    state,
		Path:     "/",
		MaxAge:   300, // 5 minutes
		HttpOnly: true,
		Secure:   cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
	})

	url := h.oidc.OAuth2Config.AuthCodeURL(state)
	http.Redirect(w, r, url, http.StatusFound)
}

// HandleCallback handles the OIDC callback after Keycloak authentication
func (h *Handler) HandleCallback(w http.ResponseWriter, r *http.Request) {
	// Branch on login vs step-up based on cookie presence and state match
	incomingState := r.URL.Query().Get("state")
	stateCookie, cookieErr := r.Cookie("oauth_state")
	isLogin := cookieErr == nil && stateCookie.Value != "" && stateCookie.Value == incomingState

	// If not a login (no matching state cookie) and step-up is configured, try step-up
	if !isLogin && h.stepUpStore != nil {
		h.handleStepUpCallback(w, r, incomingState)
		return
	}

	// Fall through to existing login flow (unchanged)
	// Verify state
	if cookieErr != nil || stateCookie.Value != incomingState {
		api.WriteError(w, http.StatusBadRequest, "INVALID_STATE", "invalid OAuth state")
		return
	}

	// Clear the state cookie
	http.SetCookie(w, &http.Cookie{
		Name:   "oauth_state",
		Value:  "",
		Path:   "/",
		MaxAge: -1,
	})

	// Exchange code for tokens
	code := r.URL.Query().Get("code")
	if code == "" {
		api.WriteError(w, http.StatusBadRequest, "MISSING_CODE", "authorization code not provided")
		return
	}

	token, err := h.oidc.OAuth2Config.Exchange(r.Context(), code)
	if err != nil {
		slog.Error("token exchange failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "TOKEN_EXCHANGE_FAILED", "failed to exchange authorization code")
		return
	}

	// Extract and verify ID token
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok {
		api.WriteError(w, http.StatusInternalServerError, "MISSING_ID_TOKEN", "no ID token in response")
		return
	}

	idToken, err := h.oidc.Verifier.Verify(r.Context(), rawIDToken)
	if err != nil {
		slog.Error("ID token verification failed", "error", err)
		api.WriteError(w, http.StatusUnauthorized, "INVALID_TOKEN", "ID token verification failed")
		return
	}

	// Extract claims
	var claims OIDCClaims
	if err := idToken.Claims(&claims); err != nil {
		slog.Error("failed to extract claims", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "CLAIMS_ERROR", "failed to extract token claims")
		return
	}

	// Determine display name
	displayName := claims.Name
	if displayName == "" {
		displayName = claims.DisplayName
	}
	if displayName == "" {
		displayName = claims.Email
	}

	// Upsert user
	user, err := h.users.UpsertFromOIDC(r.Context(), claims.Sub, claims.Email, displayName)
	if err != nil {
		slog.Error("user upsert failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "USER_ERROR", "failed to create/update user")
		return
	}

	if !IsActive(user) {
		api.WriteError(w, http.StatusForbidden, "ACCOUNT_DISABLED", "account is suspended or deleted")
		return
	}

	slog.Info("user authenticated", "user_id", user.ID, "email", user.Email, "groups", claims.Groups)

	audit.LogEvent(r.Context(), user.ID.String(), "user", "auth.login", "user", user.ID.String())

	// Sync Keycloak groups to teams + SpiceDB
	if h.groupSync != nil {
		if err := h.groupSync.SyncUserGroups(r.Context(), user.ID, claims.Groups); err != nil {
			slog.Error("group sync failed", "user_id", user.ID, "error", err)
			// Non-fatal — continue with login
		}
	}

	// Post-login hook (e.g., create personal workspace)
	if h.postLoginHook != nil {
		h.postLoginHook(r.Context(), user.ID, displayName)
	}

	// Create session
	sessionData := &SessionData{
		UserSub:     claims.Sub,
		Email:       claims.Email,
		DisplayName: displayName,
		Groups:      claims.Groups,
		Token:       token,
		AuthTime:    claimsAuthTime(claims.AuthTime),
		Acr:         claims.Acr,
	}

	sessionID, err := h.sessions.Create(r.Context(), sessionData)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "SESSION_ERROR", "failed to create session")
		return
	}

	SetSessionCookie(w, r, sessionID)

	// Redirect to app root
	http.Redirect(w, r, "/", http.StatusFound)
}

// handleStepUpCallback completes a step-up re-authentication flow.
// Exchanges the authorization code, verifies fresh ID token claims with auth_time,
// and atomically completes the step-up via the StepUpStore.
func (h *Handler) handleStepUpCallback(w http.ResponseWriter, r *http.Request, incomingState string) {
	// Guard against nil OIDC provider in dev/non-OIDC mode
	if h.oidc == nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_STATE", "OIDC provider not configured")
		return
	}

	// Exchange authorization code for tokens
	code := r.URL.Query().Get("code")
	if code == "" {
		api.WriteError(w, http.StatusBadRequest, "MISSING_CODE", "authorization code not provided")
		return
	}

	token, err := h.oidc.OAuth2Config.Exchange(r.Context(), code)
	if err != nil {
		slog.Error("step-up token exchange failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "TOKEN_EXCHANGE_FAILED", "failed to exchange authorization code")
		return
	}

	// Extract and verify ID token
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok {
		api.WriteError(w, http.StatusInternalServerError, "MISSING_ID_TOKEN", "no ID token in response")
		return
	}

	idToken, err := h.oidc.Verifier.Verify(r.Context(), rawIDToken)
	if err != nil {
		slog.Error("step-up ID token verification failed", "error", err)
		api.WriteError(w, http.StatusUnauthorized, "INVALID_TOKEN", "ID token verification failed")
		return
	}

	// Extract and validate claims
	var claims OIDCClaims
	if err := idToken.Claims(&claims); err != nil {
		slog.Error("failed to extract step-up claims", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "CLAIMS_ERROR", "failed to extract token claims")
		return
	}

	// CARRIED RULING: require a fresh auth_time for step-up (fail closed).
	// stepUpAuthTimeValid handles zero/future/window checks with 60s skew tolerance.
	authTime := time.Unix(claims.AuthTime, 0)
	now := time.Now()
	maxAge := h.stepUpMaxAge
	if maxAge == 0 {
		maxAge = 5 * time.Minute
	}
	if !stepUpAuthTimeValid(authTime, now, maxAge) {
		api.WriteError(w, http.StatusBadRequest, "INVALID_STATE", "auth_time not fresh enough for step-up")
		return
	}

	// Complete the step-up atomically via the store. When the store supports
	// rotation, the old session ID is replaced in the same transaction and the
	// browser receives the new cookie; otherwise fall back to plain Complete.
	var returnTo string
	if rotator, ok := h.stepUpStore.(interface {
		CompleteWithRotation(context.Context, string, string, time.Time, string) (string, string, error)
	}); ok {
		var newSessionID string
		returnTo, newSessionID, err = rotator.CompleteWithRotation(r.Context(), incomingState, claims.Sub, authTime, claims.Acr)
		if err == nil && newSessionID != "" {
			SetSessionCookie(w, r, newSessionID)
		}
	} else {
		returnTo, err = h.stepUpStore.Complete(r.Context(), incomingState, claims.Sub, authTime, claims.Acr)
	}
	if err != nil {
		// Store validation failed (expired, invalid state, subject mismatch, etc.)
		api.WriteError(w, http.StatusBadRequest, "INVALID_STATE", "step-up validation failed")
		return
	}

	// Redirect to the validated return_to
	http.Redirect(w, r, returnTo, http.StatusFound)
}

// HandleLogout clears the local session and redirects to Keycloak logout
func (h *Handler) HandleLogout(w http.ResponseWriter, r *http.Request) {
	sessionID := GetSessionID(r)
	if sessionID != "" {
		h.sessions.Delete(r.Context(), sessionID)
	}
	ClearSessionCookie(w, r)

	// Redirect to Keycloak end_session_endpoint to kill the SSO session
	if h.oidc != nil && h.oidc.Provider != nil {
		// Keycloak logout URL pattern
		issuer := h.oidc.Provider.Endpoint().AuthURL
		// Derive logout URL from auth URL: replace /auth with /logout
		logoutURL := issuer[:len(issuer)-len("/auth")] + "/logout"
		// Derive scheme from the request instead of forcing http:// (which would
		// downgrade the post-logout redirect on HTTPS deployments). Non-dev modes
		// always use https (TM-026).
		scheme := "http"
		if cookieSecure(r) {
			scheme = "https"
		}
		redirectURI := url.QueryEscape(scheme + "://" + r.Host + "/")
		http.Redirect(w, r, logoutURL+"?client_id="+url.QueryEscape(h.oidc.OAuth2Config.ClientID)+"&post_logout_redirect_uri="+redirectURI, http.StatusFound)
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "logged out"})
}

// isPlatformAdmin reports whether the user holds platform:system#administer via
// ReBAC (TM-004). Effective platform-admin authority is derived from this relation,
// not the Keycloak platform-admins group claim. Fail-closed: a nil checker or any
// check error yields false.
func (h *Handler) isPlatformAdmin(ctx context.Context, userID uuid.UUID) bool {
	if h.checker == nil {
		return false
	}
	allowed, err := h.checker.Check(ctx, rebac.CheckRequest{
		ResourceType: "platform",
		ResourceID:   "system",
		Permission:   "administer",
		SubjectType:  "user",
		SubjectID:    userID.String(),
	})
	return err == nil && allowed
}

// HandleMe returns the current authenticated user
func (h *Handler) HandleMe(w http.ResponseWriter, r *http.Request) {
	// Check session cookie directly (this route is outside auth middleware)
	sessionID := GetSessionID(r)
	if sessionID == "" {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	session, ok := h.sessions.Get(r.Context(), sessionID)
	if !ok {
		ClearSessionCookie(w, r)
		api.WriteError(w, http.StatusUnauthorized, "SESSION_EXPIRED", "session expired")
		return
	}

	// Try to get full user from DB (uses session data if h.users is nil).
	// platform_admin can only be derived from ReBAC when we have the internal user
	// UUID; the session-only fallback paths report false (fail-closed).
	if h.users == nil {
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"email":          session.Email,
			"display_name":   session.DisplayName,
			"groups":         session.Groups,
			"platform_admin": false,
		})
		return
	}

	user, err := h.users.GetBySub(r.Context(), session.UserSub)
	if err != nil {
		// Fail-closed but diagnosable: a user-store outage degrades to the
		// session-only response with platform_admin=false, which silently hides
		// admin UI. Log it so operators can distinguish a DB failure from a
		// genuinely absent user (see TM-004 review).
		slog.Error("HandleMe: user lookup failed, degrading to session-only response",
			"error", err, "sub", session.UserSub)
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"email":          session.Email,
			"display_name":   session.DisplayName,
			"groups":         session.Groups,
			"platform_admin": false,
		})
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"id":             user.ID,
		"email":          user.Email,
		"display_name":   user.DisplayName,
		"groups":         session.Groups,
		"platform_admin": h.isPlatformAdmin(r.Context(), user.ID),
	})
}

func generateState() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate state: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// HandleUserInfo returns user info as JSON (used by tests and API clients)
func (h *Handler) HandleUserInfo(w http.ResponseWriter, r *http.Request) {
	// For Bearer token auth, extract and validate the token
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "no authorization header")
		return
	}

	// Strip "Bearer " prefix
	if len(authHeader) < 7 || authHeader[:7] != "Bearer " {
		api.WriteError(w, http.StatusUnauthorized, "INVALID_TOKEN", "invalid authorization header format")
		return
	}

	tokenStr := authHeader[7:]

	if h.provider == nil {
		api.WriteError(w, http.StatusInternalServerError, "NOT_CONFIGURED", "auth provider not configured")
		return
	}

	// Validate through the provider, which binds the token's audience to this
	// application before trusting it (fail-closed). Calling the raw OIDC
	// UserInfo endpoint directly would accept any token minted for any client
	// in the same realm (audience confusion) -- see TM-032.
	userInfo, err := h.provider.ValidateBearerToken(r.Context(), tokenStr)
	if err != nil {
		api.WriteError(w, http.StatusUnauthorized, "INVALID_TOKEN", "token validation failed")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"sub":          userInfo.Subject,
		"email":        userInfo.Email,
		"display_name": userInfo.DisplayName,
		"groups":       userInfo.Groups,
	})
}

// oauth2StaticToken creates a static token source for UserInfo calls
func oauth2StaticToken(token string) oauth2.TokenSource {
	return oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token})
}

// claimsAuthTime converts an OIDC auth_time (unix seconds) to time.Time. A
// missing/zero auth_time at interactive login falls back to now (the user just
// authenticated); step-up enforcement separately fails closed on a zero AuthTime.
func claimsAuthTime(unix int64) time.Time {
	if unix <= 0 {
		return time.Now()
	}
	return time.Unix(unix, 0)
}
