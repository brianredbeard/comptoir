package models

import (
	"time"

	"github.com/google/uuid"
)

type Workspace struct {
	ID          uuid.UUID  `json:"id" db:"id"`
	Name        string     `json:"name" db:"name"`
	Description string     `json:"description,omitempty" db:"description"`
	OwnerID     *uuid.UUID `json:"owner_id,omitempty" db:"owner_id"`
	CostCenter  *string    `json:"cost_center,omitempty" db:"cost_center"`
	CreatedAt   time.Time  `json:"created_at" db:"created_at"`
}
