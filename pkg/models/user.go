package models

import (
	"time"

	"github.com/google/uuid"
)

// User represents a platform user
type User struct {
	ID          uuid.UUID  `json:"id" db:"id"`
	KeycloakSub string    `json:"keycloak_sub" db:"keycloak_sub"`
	Email       string    `json:"email" db:"email"`
	DisplayName string    `json:"display_name" db:"display_name"`
	AvatarURL   string    `json:"avatar_url,omitempty" db:"avatar_url"`
	Status      string    `json:"status" db:"status"`
	CreatedAt   time.Time `json:"created_at" db:"created_at"`
	LastLoginAt *time.Time `json:"last_login_at,omitempty" db:"last_login_at"`
	Groups      []string  `json:"groups,omitempty" db:"-"` // from OIDC token, not stored in DB
}
