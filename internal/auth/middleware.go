package auth

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// Middleware returns HTTP middleware that validates sessions, PATs, gateway keys, or OIDC Bearer tokens
// Order: session cookie → PAT (cpat_ prefix) → gateway key (gk_ prefix) → OIDC Bearer token
func Middleware(sessions SessionStoreInterface, users UserStoreInterface, authProvider Provider, patStore PATStoreInterface, saStore ServiceAccountUpserter, gatewayKeyStore ...*GatewayKeyStore) func(http.Handler) http.Handler {
	var gkStore *GatewayKeyStore
	if len(gatewayKeyStore) > 0 {
		gkStore = gatewayKeyStore[0]
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// 1. Try session cookie first
			if sessionID := GetSessionID(r); sessionID != "" {
				if session, ok := sessions.Get(r.Context(), sessionID); ok {
					user := userFromSession(session)
					// Enrich from DB if UserStore available (STANDARD/SCALED)
					if users != nil {
						dbUser, err := users.GetBySub(r.Context(), session.UserSub)
						if err != nil {
							// Do not fall back to session-derived identity when the
							// authoritative user row cannot be read: account status
							// cannot be verified, so fail closed.
							slog.Error("session user lookup failed", "error", err)
							api.WriteError(w, http.StatusServiceUnavailable, "AUTH_UNAVAILABLE", "authentication temporarily unavailable")
							return
						}
						if dbUser != nil {
							if !IsActive(dbUser) {
								ClearSessionCookie(w, r)
								api.WriteError(w, http.StatusUnauthorized, "ACCOUNT_DISABLED", "account is not active")
								return
							}
							user = dbUser
							user.Groups = session.Groups
						}
					}

					// Set principal context
					principal := &PrincipalContext{
						PrincipalType:   PrincipalUser,
						PrincipalID:     user.Subject,
						AuthMethod:      AuthMethodSession,
						KeycloakSubject: user.Subject,
					}
					if user.ID != uuid.Nil {
						principal.UserID = &user.ID
					}

					ctx := WithPrincipal(r.Context(), principal)
					ctx = WithUser(ctx, user)
					ctx = WithStepUpSession(ctx, &StepUpSession{
						ID:       sessionID,
						UserSub:  session.UserSub,
						Acr:      session.Acr,
						AuthTime: session.AuthTime,
						StepUpAt: session.StepUpAt,
					})
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
				ClearSessionCookie(w, r)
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
					if !IsActive(user) {
						api.WriteError(w, http.StatusUnauthorized, "ACCOUNT_DISABLED", "account is not active")
						return
					}

					// Set principal context
					principal := &PrincipalContext{
						PrincipalType:   PrincipalUser,
						PrincipalID:     user.Subject,
						AuthMethod:      AuthMethodPAT,
						Scopes:          scopes,
						KeycloakSubject: user.Subject,
					}
					if user.ID != uuid.Nil {
						principal.UserID = &user.ID
					}

					ctx := WithPrincipal(r.Context(), principal)
					ctx = WithUser(ctx, user)
					ctx = WithScopes(ctx, scopes)
					ctx = WithAccessToken(ctx, tokenStr)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}

				// 2b. Gateway key (gk_ prefix) — workspace-scoped API key
				if IsGatewayKey(tokenStr) && gkStore != nil {
					gk, err := gkStore.ValidateKey(r.Context(), tokenStr)
					if err != nil {
						api.WriteError(w, http.StatusUnauthorized, "INVALID_KEY", "invalid or expired gateway key")
						return
					}

					// Service-account-owned key: authenticate as the service account
					// (no user row). ReBAC/budget key on ServiceAccountID.
					if gk.OwnerServiceAccountID != nil {
						principal := &PrincipalContext{
							PrincipalType:         PrincipalServiceAccount,
							PrincipalID:           gk.OwnerServiceAccountID.String(),
							AuthMethod:            AuthMethodGatewayKey,
							Scopes:                gk.Scopes,
							ServiceAccountID:      gk.OwnerServiceAccountID,
							GatewayKeyID:          &gk.ID,
							GatewayKeyWorkspaceID: &gk.WorkspaceID,
						}
						ctx := WithPrincipal(r.Context(), principal)
						ctx = WithAccessToken(ctx, tokenStr)
						next.ServeHTTP(w, r.WithContext(ctx))
						go gkStore.UpdateLastUsed(context.Background(), gk.ID)
						return
					}

					// User-owned key: resolve the owner user.
					if gk.OwnerUserID == nil {
						api.WriteError(w, http.StatusUnauthorized, "INVALID_KEY", "gateway key has no owner")
						return
					}
					user, err := users.GetByID(r.Context(), *gk.OwnerUserID)
					if err != nil {
						api.WriteError(w, http.StatusUnauthorized, "USER_NOT_FOUND", "gateway key owner not found")
						return
					}
					if !IsActive(user) {
						api.WriteError(w, http.StatusUnauthorized, "ACCOUNT_DISABLED", "account is not active")
						return
					}

					principal := &PrincipalContext{
						PrincipalType:         PrincipalUser,
						PrincipalID:           user.Subject,
						AuthMethod:            AuthMethodGatewayKey,
						KeycloakSubject:       user.Subject,
						Scopes:                gk.Scopes,
						GatewayKeyID:          &gk.ID,
						GatewayKeyWorkspaceID: &gk.WorkspaceID,
					}
					if user.ID != uuid.Nil {
						principal.UserID = &user.ID
					}

					ctx := WithPrincipal(r.Context(), principal)
					ctx = WithUser(ctx, user)
					ctx = WithAccessToken(ctx, tokenStr)
					next.ServeHTTP(w, r.WithContext(ctx))

					// Update last_used_at async (non-blocking)
					go gkStore.UpdateLastUsed(context.Background(), gk.ID)
					return
				}

				// 3. OIDC Bearer token (via provider interface)
				if authProvider != nil {
					// Try extended validation for service account detection
					if extValidator, ok := authProvider.(ExtendedValidator); ok {
						identity, err := extValidator.ValidateBearerTokenExtended(r.Context(), tokenStr)
						if err != nil {
							slog.Debug("bearer token validation failed", "error", err)
							api.WriteError(w, http.StatusUnauthorized, "INVALID_TOKEN", "token validation failed")
							return
						}

						if identity.IsServiceAccount {
							// Service account - parse Subject as UUID and set ServiceAccountID
							subjectUUID, err := uuid.Parse(identity.Subject)
							if err != nil {
								slog.Error("service account has non-UUID subject",
									"client_id", identity.ClientID,
									"subject", identity.Subject,
								)
								api.WriteError(w, http.StatusUnauthorized, "INVALID_SA_IDENTITY",
									"service account identity could not be resolved")
								return
							}

							principal := &PrincipalContext{
								PrincipalType:    PrincipalServiceAccount,
								PrincipalID:      identity.ClientID,
								ServiceAccountID: &subjectUUID,
								AuthMethod:       AuthMethodClientCredential,
								KeycloakSubject:  identity.Subject,
								KeycloakClientID: &identity.ClientID,
							}

							// Record the service account in the registry (best-effort,
							// async — mirrors user upsert-on-login; never blocks auth).
							if saStore != nil {
								display := identity.DisplayName
								if display == "" {
									display = identity.ClientID
								}
								go func() {
									if err := saStore.Upsert(context.Background(), subjectUUID, identity.ClientID, display); err != nil {
										slog.Warn("service account upsert failed", "client_id", identity.ClientID, "error", err)
									}
								}()
							}

							ctx := WithPrincipal(r.Context(), principal)
							ctx = WithAccessToken(ctx, tokenStr)
							// UserFromContext will be nil for service accounts
							next.ServeHTTP(w, r.WithContext(ctx))
							return
						}

						// Regular user - proceed with upsert
						user, err := users.UpsertFromOIDC(r.Context(), identity.Subject, identity.Email, identity.DisplayName)
						if err != nil {
							slog.Error("user upsert from bearer token failed", "error", err)
							api.WriteError(w, http.StatusInternalServerError, "USER_ERROR", "failed to create user")
							return
						}
						if !IsActive(user) {
							api.WriteError(w, http.StatusUnauthorized, "ACCOUNT_DISABLED", "account is not active")
							return
						}
						user.Groups = identity.Groups

						principal := &PrincipalContext{
							PrincipalType:   PrincipalUser,
							PrincipalID:     user.Subject,
							AuthMethod:      AuthMethodOIDCBearer,
							KeycloakSubject: user.Subject,
						}
						if user.ID != uuid.Nil {
							principal.UserID = &user.ID
						}

						ctx := WithPrincipal(r.Context(), principal)
						ctx = WithUser(ctx, user)
						ctx = WithAccessToken(ctx, tokenStr)
						next.ServeHTTP(w, r.WithContext(ctx))
						return
					}

					// Fallback to old ValidateBearerToken for other providers
					userInfo, err := authProvider.ValidateBearerToken(r.Context(), tokenStr)
					if err != nil {
						slog.Debug("bearer token validation failed", "error", err)
						api.WriteError(w, http.StatusUnauthorized, "INVALID_TOKEN", "token validation failed")
						return
					}

					user, err := users.UpsertFromOIDC(r.Context(), userInfo.Subject, userInfo.Email, userInfo.DisplayName)
					if err != nil {
						slog.Error("user upsert from bearer token failed", "error", err)
						api.WriteError(w, http.StatusInternalServerError, "USER_ERROR", "failed to create user")
						return
					}
					if !IsActive(user) {
						api.WriteError(w, http.StatusUnauthorized, "ACCOUNT_DISABLED", "account is not active")
						return
					}
					user.Groups = userInfo.Groups

					// Set principal context
					principal := &PrincipalContext{
						PrincipalType:   PrincipalUser,
						PrincipalID:     user.Subject,
						AuthMethod:      AuthMethodOIDCBearer,
						KeycloakSubject: user.Subject,
					}
					if user.ID != uuid.Nil {
						principal.UserID = &user.ID
					}

					ctx := WithPrincipal(r.Context(), principal)
					ctx = WithUser(ctx, user)
					ctx = WithAccessToken(ctx, tokenStr)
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
		Subject:     session.UserSub,
		Email:       session.Email,
		DisplayName: session.DisplayName,
		Groups:      session.Groups,
	}
}
