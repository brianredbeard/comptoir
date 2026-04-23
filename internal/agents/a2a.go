package agents

import (
	"encoding/json"

	"github.com/redhat/chatplatform/pkg/models"
)

// ProjectAgentCard converts a WorkspaceInterface into an A2A v1.0.0 Agent Card
func ProjectAgentCard(iface *models.WorkspaceInterface, baseURL string) *models.A2AAgentCard {
	// Use a2a_overrides if present, otherwise use interface fields
	name := iface.Name
	description := iface.Description
	var tags, examples []string

	if len(iface.A2AOverrides) > 0 {
		var overrides models.A2AOverridesSpec
		if err := json.Unmarshal(iface.A2AOverrides, &overrides); err == nil {
			if overrides.Name != "" {
				name = overrides.Name
			}
			if overrides.Description != "" {
				description = overrides.Description
			}
			tags = overrides.Tags
			examples = overrides.Examples
		}
	}

	// Build URL for this interface
	url := baseURL

	// Build skill from interface
	skill := models.A2ASkill{
		ID:          iface.Slug,
		Name:        name,
		Description: description,
		Tags:        tags,
		Examples:    examples,
	}

	// Derive input/output modes from schemas
	var inputModes, outputModes []string
	if len(iface.InputSchema) > 0 {
		inputModes = []string{"application/json"} // Default — schema implies JSON
	}
	if len(iface.OutputSchema) > 0 {
		outputModes = []string{"application/json"}
	}
	skill.InputModes = inputModes
	skill.OutputModes = outputModes

	// Build capabilities
	capabilities := models.A2ACapabilities{
		Streaming:         iface.InvocationMode == "stream",
		PushNotifications: false,
		ExtendedAgentCard: false,
	}

	// Build security schemes from auth_policy
	var securitySchemes map[string]interface{}
	var security []map[string][]string

	if len(iface.AuthPolicy) > 0 {
		var authPolicy models.AuthPolicySpec
		if err := json.Unmarshal(iface.AuthPolicy, &authPolicy); err == nil && len(authPolicy.Schemes) > 0 {
			securitySchemes = make(map[string]interface{})
			security = make([]map[string][]string, 0)

			for _, scheme := range authPolicy.Schemes {
				if scheme == "bearer" {
					securitySchemes["bearer"] = map[string]interface{}{
						"type":         "http",
						"scheme":       "bearer",
						"bearerFormat": "JWT",
					}
					security = append(security, map[string][]string{"bearer": authPolicy.Scopes})
				}
			}
		}
	}

	return &models.A2AAgentCard{
		Name:               name,
		Description:        description,
		Version:            iface.VersionString,
		URL:                url,
		Capabilities:       capabilities,
		Skills:             []models.A2ASkill{skill},
		DefaultInputModes:  inputModes,
		DefaultOutputModes: outputModes,
		SecuritySchemes:    securitySchemes,
		Security:           security,
	}
}
