package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// AgentSchedule represents a cron-based trigger for an installed agent
type AgentSchedule struct {
	ID          uuid.UUID       `json:"id" db:"id"`
	WorkspaceID uuid.UUID       `json:"workspace_id" db:"workspace_id"`
	InstallID   uuid.UUID       `json:"install_id" db:"install_id"`
	Name        string          `json:"name" db:"name"`
	CronExpr    string          `json:"cron_expr" db:"cron_expr"`
	Timezone    string          `json:"timezone" db:"timezone"`
	Enabled     bool            `json:"enabled" db:"enabled"`
	NextRunAt   *time.Time      `json:"next_run_at,omitempty" db:"next_run_at"`
	LastRunAt   *time.Time      `json:"last_run_at,omitempty" db:"last_run_at"`
	LastRunID   *uuid.UUID      `json:"last_run_id,omitempty" db:"last_run_id"`
	InputParams json.RawMessage `json:"input_params,omitempty" db:"input_params"`
	CreatedBy   *uuid.UUID      `json:"created_by,omitempty" db:"created_by"`
	CreatedAt   time.Time       `json:"created_at" db:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at" db:"updated_at"`
}

// DirectoryEntry is a read-only DTO for published blueprint search results
type DirectoryEntry struct {
	BlueprintID      uuid.UUID       `json:"blueprint_id"`
	WorkspaceID      uuid.UUID       `json:"workspace_id"`
	Slug             string          `json:"slug"`
	Name             string          `json:"name"`
	Description      string          `json:"description"`
	Visibility       string          `json:"visibility"`
	CurrentVersionID *uuid.UUID      `json:"current_version_id,omitempty"`
	LatestVersion    string          `json:"latest_version,omitempty"`
	Manifest         json.RawMessage `json:"manifest,omitempty"`
	InterfaceCount   int             `json:"interface_count"`
	InstallCount     int             `json:"install_count"`
	PublishedAt      time.Time       `json:"published_at"`
	WorkspaceName    string          `json:"workspace_name,omitempty"`
}
