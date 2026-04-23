package models

import (
	"time"

	"github.com/google/uuid"
)

// User represents a platform user
type User struct {
	ID                uuid.UUID  `json:"id" db:"id"`
	Subject           string     `json:"keycloak_sub" db:"keycloak_sub"` // Provider-neutral identity (JSON/DB use legacy name for compatibility)
	Email             string     `json:"email" db:"email"`
	DisplayName       string     `json:"display_name" db:"display_name"`
	AvatarURL         *string    `json:"avatar_url,omitempty" db:"avatar_url"`
	Status            string     `json:"status" db:"status"`
	DefaultCostCenter string     `json:"default_cost_center,omitempty" db:"default_cost_center"`
	MonthlyBudgetUSD  *float64   `json:"monthly_budget_usd,omitempty" db:"monthly_budget_usd"`
	BudgetResetDay    int        `json:"budget_reset_day" db:"budget_reset_day"`
	CreatedAt         time.Time  `json:"created_at" db:"created_at"`
	LastLoginAt       *time.Time `json:"last_login_at,omitempty" db:"last_login_at"`
	Groups            []string   `json:"groups,omitempty" db:"-"` // from OIDC token, not stored in DB
}
