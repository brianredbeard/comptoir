package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// AgentRun represents an execution instance of an installed agent
type AgentRun struct {
	ID                  uuid.UUID       `json:"id" db:"id"`
	WorkspaceID         uuid.UUID       `json:"workspace_id" db:"workspace_id"`
	InstallID           *uuid.UUID      `json:"install_id" db:"install_id"` // Nullable after install delete
	Status              string          `json:"status" db:"status"`
	TriggerType         string          `json:"trigger_type" db:"trigger_type"`
	TriggerRef          *uuid.UUID      `json:"trigger_ref,omitempty" db:"trigger_ref"`
	InitiatedBy         *uuid.UUID      `json:"initiated_by,omitempty" db:"initiated_by"`
	StartedAt           *time.Time      `json:"started_at,omitempty" db:"started_at"`
	CompletedAt         *time.Time      `json:"completed_at,omitempty" db:"completed_at"`
	ErrorMessage        *string         `json:"error_message,omitempty" db:"error_message"`
	Artifacts           json.RawMessage `json:"artifacts,omitempty" db:"artifacts"`
	EventHistory        json.RawMessage `json:"event_history" db:"event_history"`
	BillingWorkspaceID  uuid.UUID       `json:"billing_workspace_id" db:"billing_workspace_id"`
	CreatedAt           time.Time       `json:"created_at" db:"created_at"`
}

// RunEventEntry is a single event in the run's event history
type RunEventEntry struct {
	Status    string                 `json:"status"`
	Timestamp time.Time              `json:"timestamp"`
	Detail    string                 `json:"detail,omitempty"`
	Data      map[string]interface{} `json:"data,omitempty"`
}
