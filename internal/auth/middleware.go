package auth

import (
	"net/http"

	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// Middleware returns HTTP middleware that validates sessions and sets user context
func Middleware(sessions *SessionStore, users *UserStore) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sessionID := GetSessionID(r)
			if sessionID == "" {
				api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "no session")
				return
			}

			session, ok := sessions.Get(sessionID)
			if !ok {
				ClearSessionCookie(w)
				api.WriteError(w, http.StatusUnauthorized, "SESSION_EXPIRED", "session expired")
				return
			}

			// Build user from session data
			user := &models.User{
				KeycloakSub: session.UserSub,
				Email:       session.Email,
				DisplayName: session.DisplayName,
				Groups:      session.Groups,
			}

			// Try to get full user from DB (with ID)
			if dbUser, err := users.GetBySub(r.Context(), session.UserSub); err == nil {
				user = dbUser
				user.Groups = session.Groups // Groups come from OIDC, not DB
			}

			ctx := WithUser(r.Context(), user)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
