package auth

import "github.com/google/uuid"

// PrincipalType identifies the kind of authenticated actor
type PrincipalType string

const (
	PrincipalUser           PrincipalType = "user"
	PrincipalServiceAccount PrincipalType = "service_account"
)

// AuthMethod identifies how the principal was authenticated
type AuthMethod string

const (
	AuthMethodSession          AuthMethod = "session"
	AuthMethodOIDCBearer       AuthMethod = "oidc_bearer"
	AuthMethodPAT              AuthMethod = "pat"
	AuthMethodClientCredential AuthMethod = "client_credentials"
)

// PrincipalContext captures the authenticated actor and auth method in request context
type PrincipalContext struct {
	PrincipalType PrincipalType
	PrincipalID   string

	// Type-specific IDs
	UserID           *uuid.UUID
	ServiceAccountID *uuid.UUID

	// Auth metadata
	AuthMethod AuthMethod
	Scopes     []string

	// Keycloak identity
	KeycloakSubject  string
	KeycloakClientID *string
}
