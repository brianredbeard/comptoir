package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// AgentInstall represents a linked fork of a blueprint version in a consumer workspace
type AgentInstall struct {
	ID                 uuid.UUID       `json:"id" db:"id"`
	WorkspaceID        uuid.UUID       `json:"workspace_id" db:"workspace_id"`
	BlueprintID        *uuid.UUID      `json:"blueprint_id" db:"blueprint_id"`                 // Nullable after blueprint delete
	BlueprintVersionID *uuid.UUID      `json:"blueprint_version_id" db:"blueprint_version_id"` // Nullable after blueprint delete
	DisplayName        string          `json:"display_name" db:"display_name"`
	Status             string          `json:"status" db:"status"`
	UpdateChannel      string          `json:"update_channel" db:"update_channel"`
	Overrides          json.RawMessage `json:"overrides,omitempty" db:"overrides"`
	CreatedBy          *uuid.UUID      `json:"created_by,omitempty" db:"created_by"`
	CreatedAt          time.Time       `json:"created_at" db:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at" db:"updated_at"`
	// Fields populated via JOIN queries (not in DB)
	BlueprintName string `json:"blueprint_name,omitempty" db:"-"`
	VersionString string `json:"version_string,omitempty" db:"-"`
}

// InstallOverrides is the structured payload stored in agent_installs.overrides
type InstallOverrides struct {
	DisplayName string                 `json:"display_name,omitempty"`
	ModelFamily string                 `json:"model_family,omitempty"`
	ToolConfig  map[string]interface{} `json:"tool_config,omitempty"`
}
