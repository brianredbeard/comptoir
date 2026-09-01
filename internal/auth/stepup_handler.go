package auth

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/redhat/chatplatform/pkg/api"
	"golang.org/x/oauth2"
)

// validateReturnTo validates a return_to parameter for step-up redirects.
// Empty string returns "/"; otherwise must be a same-origin path with optional query.
// Rejects absolute URLs, scheme-prefixed URLs, double-slash prefixes, backslashes,
// and URLs with hosts. Uses escaped path to prevent percent-encoding bypasses.
func validateReturnTo(raw string) (string, error) {
	if raw == "" {
		return "/", nil
	}

	// Reject backslash in raw input (prevents \evil.com browser normalization)
	if strings.ContainsAny(raw, "\\") {
		return "", errors.New("invalid return_to: contains backslash")
	}

	// Reject protocol-relative prefix in raw input
	if strings.HasPrefix(raw, "//") {
		return "", errors.New("invalid return_to: protocol-relative URL")
	}

	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("invalid return_to: parse error")
	}

	// Reject absolute URLs (scheme set) or URLs with a host component
	if u.IsAbs() {
		return "", errors.New("invalid return_to: absolute URL")
	}
	if u.Host != "" {
		return "", errors.New("invalid return_to: URL with host")
	}

	// Validate decoded path to ensure it's safe even if decoded
	path := u.Path
	if path == "" {
		path = "/"
	}

	// Ensure path starts with / (same-origin path-only)
	if !strings.HasPrefix(path, "/") {
		return "", errors.New("invalid return_to: path must start with /")
	}

	// Reject protocol-relative or backslash patterns in decoded path
	// (prevents /%2f%2fevil.com from decoding to //evil.com)
	if len(path) > 1 && (path[1] == '/' || path[1] == '\\') {
		return "", errors.New("invalid return_to: protocol-relative or invalid path")
	}

	// Use escaped path for return value to prevent percent-encoding bypasses
	escapedPath := u.EscapedPath()
	if escapedPath == "" {
		escapedPath = "/"
	}

	// Reconstruct path with optional query using escaped path
	result := escapedPath
	if u.RawQuery != "" {
		result = escapedPath + "?" + u.RawQuery
	}

	return result, nil
}

// HandleStepUp initiates a step-up re-authentication.
// Requires a session principal with a StepUpSession; initiates an OIDC flow with
// max_age=0 and prompt=login to force fresh authentication.
func (h *Handler) HandleStepUp(w http.ResponseWriter, r *http.Request) {
	principal := PrincipalFromContext(r.Context())
	su := StepUpSessionFromContext(r.Context())

	// Require both session principal and step-up session context
	if principal == nil || su == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "session principal required for step-up")
		return
	}

	if h.oidc == nil {
		api.WriteError(w, http.StatusInternalServerError, "OIDC_NOT_CONFIGURED", "OIDC provider not configured")
		return
	}

	// Generate a state for CSRF protection
	state, err := generateState()
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to generate state")
		return
	}

	// Validate and normalize return_to parameter
	returnTo, err := validateReturnTo(r.URL.Query().Get("return_to"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_RETURN_TO", "invalid return_to parameter")
		return
	}

	// Persist the step-up state with a TTL (10 minutes)
	ttl := 10 * time.Minute
	if err := h.stepUpStore.Begin(r.Context(), state, su.ID, su.UserSub, returnTo, ttl); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to begin step-up")
		return
	}

	// Build the OIDC authorization URL with max_age=0 and prompt=login
	authURL := h.oidc.OAuth2Config.AuthCodeURL(
		state,
		oauth2.SetAuthURLParam("max_age", "0"),
		oauth2.SetAuthURLParam("prompt", "login"),
	)

	http.Redirect(w, r, authURL, http.StatusFound)
}

// RegisterStepUpRoutes mounts the step-up endpoint on the given router
func (h *Handler) RegisterStepUpRoutes(r chi.Router) {
	r.Get("/auth/step-up", h.HandleStepUp)
}

// stepUpAuthTimeValid validates that an OIDC auth_time is fresh within the window.
// Used by step-up to enforce that the IdP honored max_age=0 and prompt=login.
// Accepts authTime up to 60s in the future (clock skew tolerance), within the configured
// window, and rejects zero authTime. Returns true if valid, false otherwise.
func stepUpAuthTimeValid(authTime, now time.Time, window time.Duration) bool {
	if authTime.IsZero() {
		return false
	}
	skew := 60 * time.Second
	// Reject if authTime is too far in the future (beyond skew tolerance)
	if authTime.After(now.Add(skew)) {
		return false
	}
	// Reject if authTime is older than the configured window
	age := now.Sub(authTime)
	return age <= window
}
