package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// WorkspaceInterface represents a callable contract at the workspace boundary
type WorkspaceInterface struct {
	ID                 uuid.UUID       `json:"id" db:"id"`
	WorkspaceID        uuid.UUID       `json:"workspace_id" db:"workspace_id"`
	BlueprintVersionID uuid.UUID       `json:"blueprint_version_id" db:"blueprint_version_id"`
	Slug               string          `json:"slug" db:"slug"`
	Name               string          `json:"name" db:"name"`
	Description        string          `json:"description,omitempty" db:"description"`
	Status             string          `json:"status" db:"status"`
	InvocationMode     string          `json:"invocation_mode" db:"invocation_mode"`
	AuthPolicy         json.RawMessage `json:"auth_policy,omitempty" db:"auth_policy"`
	ExposurePolicy     string          `json:"exposure_policy" db:"exposure_policy"`
	InputSchema        json.RawMessage `json:"input_schema,omitempty" db:"input_schema"`
	OutputSchema       json.RawMessage `json:"output_schema,omitempty" db:"output_schema"`
	A2AOverrides       json.RawMessage `json:"a2a_overrides,omitempty" db:"a2a_overrides"`
	CreatedAt          time.Time       `json:"created_at" db:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at" db:"updated_at"`
	// JOIN fields
	BlueprintName string `json:"blueprint_name,omitempty" db:"-"`
	BlueprintSlug string `json:"blueprint_slug,omitempty" db:"-"`
	WorkspaceName string `json:"workspace_name,omitempty" db:"-"`
	VersionString string `json:"version_string,omitempty" db:"-"`
}

// A2AAgentCard represents an A2A Protocol v1.0.0 Agent Card
type A2AAgentCard struct {
	Name               string                  `json:"name"`
	Description        string                  `json:"description"`
	Version            string                  `json:"version"`
	URL                string                  `json:"url"`
	DocumentationURL   string                  `json:"documentationUrl,omitempty"`
	IconURL            string                  `json:"iconUrl,omitempty"`
	Provider           *A2AProvider            `json:"provider,omitempty"`
	Capabilities       A2ACapabilities         `json:"capabilities"`
	Skills             []A2ASkill              `json:"skills"`
	DefaultInputModes  []string                `json:"defaultInputModes,omitempty"`
	DefaultOutputModes []string                `json:"defaultOutputModes,omitempty"`
	SecuritySchemes    map[string]interface{}  `json:"securitySchemes,omitempty"`
	Security           []map[string][]string   `json:"security,omitempty"`
}

// A2AProvider represents the provider information in an Agent Card
type A2AProvider struct {
	Organization string `json:"organization"`
	URL          string `json:"url,omitempty"`
	ContactEmail string `json:"contactEmail,omitempty"`
}

// A2ACapabilities declares what the agent supports
type A2ACapabilities struct {
	Streaming          bool `json:"streaming"`
	PushNotifications  bool `json:"pushNotifications"`
	ExtendedAgentCard  bool `json:"extendedAgentCard"`
}

// A2ASkill represents a discrete capability in an Agent Card
type A2ASkill struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags,omitempty"`
	Examples    []string `json:"examples,omitempty"`
	InputModes  []string `json:"inputModes,omitempty"`
	OutputModes []string `json:"outputModes,omitempty"`
}

// AuthPolicySpec is the structured payload for workspace_interfaces.auth_policy
type AuthPolicySpec struct {
	Schemes []string `json:"schemes,omitempty"` // e.g. ["bearer", "apiKey"]
	Scopes  []string `json:"scopes,omitempty"`  // e.g. ["agent:execute"]
}

// A2AOverridesSpec is the structured payload for workspace_interfaces.a2a_overrides
type A2AOverridesSpec struct {
	Name        string   `json:"name,omitempty"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Examples    []string `json:"examples,omitempty"`
}
