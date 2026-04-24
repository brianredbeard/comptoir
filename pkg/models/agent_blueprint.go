package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// AgentBlueprint represents a reusable agent product definition
type AgentBlueprint struct {
	ID               uuid.UUID  `json:"id" db:"id"`
	WorkspaceID      uuid.UUID  `json:"workspace_id" db:"workspace_id"`
	Slug             string     `json:"slug" db:"slug"`
	Name             string     `json:"name" db:"name"`
	Description      string     `json:"description,omitempty" db:"description"`
	Status           string     `json:"status" db:"status"`
	Visibility       string     `json:"visibility" db:"visibility"`
	CurrentVersionID *uuid.UUID `json:"current_version_id,omitempty" db:"current_version_id"`
	CreatedBy        *uuid.UUID `json:"created_by,omitempty" db:"created_by"`
	CreatedAt        time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at" db:"updated_at"`
}

// AgentBlueprintVersion represents an immutable versioned snapshot of a blueprint
type AgentBlueprintVersion struct {
	ID          uuid.UUID       `json:"id" db:"id"`
	BlueprintID uuid.UUID       `json:"blueprint_id" db:"blueprint_id"`
	Version     string          `json:"version" db:"version"`
	Manifest    json.RawMessage `json:"manifest" db:"manifest"`
	PublishedAt time.Time       `json:"published_at" db:"published_at"`
	CreatedBy   *uuid.UUID      `json:"created_by,omitempty" db:"created_by"`
	CreatedAt   time.Time       `json:"created_at" db:"created_at"`
}

// BlueprintManifest is the structured payload stored in agent_blueprint_versions.manifest
type BlueprintManifest struct {
	Instructions      string                 `json:"instructions"`
	InterfaceSchema   map[string]interface{} `json:"interface_schema,omitempty"`
	ToolRequirements  []ToolRequirement      `json:"tool_requirements,omitempty"`
	ExecutionContract *ExecutionContract     `json:"execution_contract,omitempty"`
}

// ToolRequirement describes a required tool/connector
type ToolRequirement struct {
	Name     string `json:"name"`
	Category string `json:"category"`
	Required bool   `json:"required"`
}

// ExecutionContract describes model and runtime requirements
type ExecutionContract struct {
	ModelFamilies []string `json:"model_families,omitempty"`
	RuntimeImage  string   `json:"runtime_image,omitempty"`
}
