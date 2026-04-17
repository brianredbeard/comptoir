package auth

import (
	"log/slog"
	"net/http"
	"strings"

	"golang.org/x/oauth2"

	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// Middleware returns HTTP middleware that validates sessions, PATs, or OIDC Bearer tokens
// Order: session cookie → PAT (cpat_ prefix) → OIDC Bearer token
func Middleware(sessions *SessionStore, users *UserStore, oidc *OIDCProvider, patStore *PATStore) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// 1. Try session cookie first
			if sessionID := GetSessionID(r); sessionID != "" {
				if session, ok := sessions.Get(sessionID); ok {
					user := userFromSession(session)
					if dbUser, err := users.GetBySub(r.Context(), session.UserSub); err == nil {
						user = dbUser
						user.Groups = session.Groups
					}
					ctx := WithUser(r.Context(), user)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
				ClearSessionCookie(w)
			}

			// Try Bearer token
			if authHeader := r.Header.Get("Authorization"); strings.HasPrefix(authHeader, "Bearer ") {
				tokenStr := authHeader[7:]

				// 2. Check if PAT (cpat_ prefix) — cheaper than OIDC
				if IsPAT(tokenStr) && patStore != nil {
					userID, scopes, err := patStore.ValidateToken(r.Context(), tokenStr)
					if err != nil {
						api.WriteError(w, http.StatusUnauthorized, "INVALID_TOKEN", "invalid or expired token")
						return
					}

					// Look up user from DB
					user, err := users.GetByID(r.Context(), userID)
					if err != nil {
						api.WriteError(w, http.StatusUnauthorized, "USER_NOT_FOUND", "token user not found")
						return
					}

					ctx := WithUser(r.Context(), user)
					ctx = WithScopes(ctx, scopes)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}

				// 3. OIDC Bearer token
				if oidc != nil {
					tokenSource := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: tokenStr})
					userInfo, err := oidc.Provider.UserInfo(r.Context(), tokenSource)
					if err != nil {
						slog.Debug("userinfo validation failed", "error", err)
						api.WriteError(w, http.StatusUnauthorized, "INVALID_TOKEN", "token validation failed")
						return
					}

					var claims OIDCClaims
					if err := userInfo.Claims(&claims); err != nil {
						slog.Error("failed to extract userinfo claims", "error", err)
						api.WriteError(w, http.StatusUnauthorized, "CLAIMS_ERROR", "failed to extract claims")
						return
					}

					displayName := claims.Name
					if displayName == "" {
						displayName = claims.DisplayName
					}
					if displayName == "" {
						displayName = claims.Email
					}

					user, err := users.UpsertFromOIDC(r.Context(), claims.Sub, claims.Email, displayName)
					if err != nil {
						slog.Error("user upsert from bearer token failed", "error", err)
						api.WriteError(w, http.StatusInternalServerError, "USER_ERROR", "failed to create user")
						return
					}
					user.Groups = claims.Groups

					ctx := WithUser(r.Context(), user)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}

				api.WriteError(w, http.StatusUnauthorized, "INVALID_TOKEN", "OIDC provider not configured")
				return
			}

			api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "no session or token")
		})
	}
}

func userFromSession(session *SessionData) *models.User {
	return &models.User{
		KeycloakSub: session.UserSub,
		Email:       session.Email,
		DisplayName: session.DisplayName,
		Groups:      session.Groups,
	}
}
