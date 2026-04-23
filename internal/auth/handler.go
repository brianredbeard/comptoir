package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/audit"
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
	users         *UserStore
	groupSync     *GroupSyncer
	postLoginHook PostLoginHook
}

// NewHandler creates a new auth handler
func NewHandler(oidc *OIDCProvider, sessions SessionStoreInterface, users *UserStore, groupSync *GroupSyncer, postLoginHook PostLoginHook) *Handler {
	var provider Provider
	if oidc != nil {
		provider = NewOIDCAuthProvider(oidc)
	}
	return &Handler{
		provider:      provider,
		oidc:          oidc,
		sessions:      sessions,
		users:         users,
		groupSync:     groupSync,
		postLoginHook: postLoginHook,
	}
}

// WithProvider sets the auth provider (allows runtime provider injection)
func (h *Handler) WithProvider(provider Provider) *Handler {
	h.provider = provider
	return h
}

// HandleLogin redirects to Keycloak authorization endpoint
func (h *Handler) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if h.oidc == nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_AUTH_MODE", "OIDC login not available in this mode — use /auth/local/login")
		return
	}

	state, err := generateState()
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to generate state")
		return
	}

	// Store state in a short-lived cookie for CSRF protection
	// Secure flag only set when accessed via HTTPS (not local dev over HTTP)
	isSecure := r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
	http.SetCookie(w, &http.Cookie{
		Name:     "oauth_state",
		Value:    state,
		Path:     "/",
		MaxAge:   300, // 5 minutes
		HttpOnly: true,
		Secure:   isSecure,
		SameSite: http.SameSiteLaxMode,
	})

	url := h.oidc.OAuth2Config.AuthCodeURL(state)
	http.Redirect(w, r, url, http.StatusFound)
}

// HandleCallback handles the OIDC callback after Keycloak authentication
func (h *Handler) HandleCallback(w http.ResponseWriter, r *http.Request) {
	// Verify state
	stateCookie, err := r.Cookie("oauth_state")
	if err != nil || stateCookie.Value != r.URL.Query().Get("state") {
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
	}

	sessionID, err := h.sessions.Create(r.Context(), sessionData)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "SESSION_ERROR", "failed to create session")
		return
	}

	SetSessionCookie(w, sessionID)

	// Redirect to app root
	http.Redirect(w, r, "/", http.StatusFound)
}

// HandleLogout clears the local session and redirects to Keycloak logout
func (h *Handler) HandleLogout(w http.ResponseWriter, r *http.Request) {
	sessionID := GetSessionID(r)
	if sessionID != "" {
		h.sessions.Delete(r.Context(), sessionID)
	}
	ClearSessionCookie(w)

	// Redirect to Keycloak end_session_endpoint to kill the SSO session
	if h.oidc != nil && h.oidc.Provider != nil {
		// Keycloak logout URL pattern
		issuer := h.oidc.Provider.Endpoint().AuthURL
		// Derive logout URL from auth URL: replace /auth with /logout
		logoutURL := issuer[:len(issuer)-len("/auth")] + "/logout"
		redirectURI := "http://" + r.Host + "/"
		http.Redirect(w, r, logoutURL+"?client_id="+h.oidc.OAuth2Config.ClientID+"&post_logout_redirect_uri="+redirectURI, http.StatusFound)
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "logged out"})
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
		ClearSessionCookie(w)
		api.WriteError(w, http.StatusUnauthorized, "SESSION_EXPIRED", "session expired")
		return
	}

	// Try to get full user from DB (nil in LOCAL mode — use session data)
	if h.users == nil {
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"email":        session.Email,
			"display_name": session.DisplayName,
			"groups":       session.Groups,
		})
		return
	}

	user, err := h.users.GetBySub(r.Context(), session.UserSub)
	if err != nil {
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"email":        session.Email,
			"display_name": session.DisplayName,
			"groups":       session.Groups,
		})
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"id":           user.ID,
		"email":        user.Email,
		"display_name": user.DisplayName,
		"groups":       session.Groups,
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

	// Verify the access token with OIDC provider
	userInfo, err := h.oidc.Provider.UserInfo(r.Context(), oauth2StaticToken(tokenStr))
	if err != nil {
		api.WriteError(w, http.StatusUnauthorized, "INVALID_TOKEN", "token validation failed")
		return
	}

	var info map[string]interface{}
	if err := userInfo.Claims(&info); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "CLAIMS_ERROR", "failed to extract claims")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(info)
}

// oauth2StaticToken creates a static token source for UserInfo calls
func oauth2StaticToken(token string) oauth2.TokenSource {
	return oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token})
}

// LocalLoginRequest is the request body for local login
type LocalLoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// HandleLocalLogin handles local username/password login
func (h *Handler) HandleLocalLogin(w http.ResponseWriter, r *http.Request) {
	var req LocalLoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	if req.Username == "" || req.Password == "" {
		api.WriteError(w, http.StatusBadRequest, "MISSING_CREDENTIALS", "username and password required")
		return
	}

	// Cast provider to LocalAuthProvider
	localProvider, ok := h.provider.(*LocalAuthProvider)
	if !ok {
		api.WriteError(w, http.StatusBadRequest, "INVALID_AUTH_MODE", "local login not available in this mode")
		return
	}

	userInfo, err := localProvider.Login(r.Context(), req.Username, req.Password)
	if err != nil {
		slog.Warn("local login failed", "username", req.Username, "error", err)
		api.WriteError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "invalid username or password")
		return
	}

	// In LOCAL mode, create a user object from local auth info (no Postgres UserStore)
	user := userInfo.ToUser()

	// If Postgres UserStore is available, upsert for consistency
	if h.users != nil {
		dbUser, err := h.users.UpsertFromOIDC(r.Context(), userInfo.Subject, userInfo.Email, userInfo.DisplayName)
		if err != nil {
			slog.Error("user upsert failed", "error", err)
			api.WriteError(w, http.StatusInternalServerError, "USER_ERROR", "failed to create user")
			return
		}
		user = dbUser
	}

	slog.Info("user authenticated (local)", "user_id", user.ID, "username", req.Username)

	// Post-login hook (e.g., create personal workspace)
	if h.postLoginHook != nil {
		h.postLoginHook(r.Context(), user.ID, userInfo.DisplayName)
	}

	// Create session
	sessionData := &SessionData{
		UserSub:     userInfo.Subject,
		Email:       userInfo.Email,
		DisplayName: userInfo.DisplayName,
		Groups:      []string{}, // No groups in LOCAL mode
	}

	sessionID, err := h.sessions.Create(r.Context(), sessionData)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "SESSION_ERROR", "failed to create session")
		return
	}

	SetSessionCookie(w, sessionID)

	// Check if password must be changed
	localUser, _ := localProvider.GetUser(r.Context(), req.Username)
	if localUser != nil && localUser.PasswordMustChange {
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"status":               "authenticated",
			"password_must_change": true,
		})
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "authenticated"})
}
