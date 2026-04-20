package prompts

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// PromptVariable defines a typed variable in a prompt template
type PromptVariable struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Options  []string `json:"options,omitempty"`
	Default  string   `json:"default,omitempty"`
	Required bool     `json:"required,omitempty"`
}

var (
	commandRegex = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	validTypes   = map[string]bool{
		"text":     true,
		"textarea": true,
		"select":   true,
		"number":   true,
		"date":     true,
	}
)

// generateCommand creates a slug from a template name
func generateCommand(name string) string {
	// Convert to lowercase
	slug := strings.ToLower(name)

	// Replace spaces and special chars with hyphens
	slug = regexp.MustCompile(`[^a-z0-9-]+`).ReplaceAllString(slug, "-")

	// Remove leading/trailing hyphens
	slug = strings.Trim(slug, "-")

	// Collapse multiple hyphens
	slug = regexp.MustCompile(`-+`).ReplaceAllString(slug, "-")

	// Truncate to 32 chars
	if len(slug) > 32 {
		slug = slug[:32]
	}

	// Ensure starts with a letter
	if len(slug) == 0 || (slug[0] < 'a' || slug[0] > 'z') {
		slug = "cmd-" + slug
	}

	return slug
}

// validateCommand checks if a command slug is valid
func validateCommand(command string) error {
	if command == "" {
		return fmt.Errorf("command cannot be empty")
	}
	if len(command) > 32 {
		return fmt.Errorf("command exceeds 32 characters")
	}
	if !commandRegex.MatchString(command) {
		return fmt.Errorf("invalid command format: must start with letter, lowercase, hyphens allowed")
	}
	return nil
}

// validateVariables checks if variable definitions are valid
func validateVariables(vars []PromptVariable) error {
	namesSeen := make(map[string]bool)

	for i, v := range vars {
		// Check name
		if v.Name == "" {
			return fmt.Errorf("variable %d: name is required", i)
		}
		if !regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`).MatchString(v.Name) {
			return fmt.Errorf("variable %q: name must be alphanumeric with underscores", v.Name)
		}
		if namesSeen[v.Name] {
			return fmt.Errorf("variable %q: duplicate name", v.Name)
		}
		namesSeen[v.Name] = true

		// Check type
		if !validTypes[v.Type] {
			return fmt.Errorf("variable %q: unknown type %q", v.Name, v.Type)
		}

		// Check type-specific requirements
		if v.Type == "select" {
			if len(v.Options) == 0 {
				return fmt.Errorf("select variable %q requires options", v.Name)
			}
		}
	}

	return nil
}

// ParseAndValidateVariables parses and validates variables JSON
func ParseAndValidateVariables(data []byte) ([]PromptVariable, error) {
	if len(data) == 0 {
		return []PromptVariable{}, nil
	}

	var vars []PromptVariable
	if err := json.Unmarshal(data, &vars); err != nil {
		return nil, fmt.Errorf("invalid variables JSON: %w", err)
	}

	if err := validateVariables(vars); err != nil {
		return nil, err
	}

	return vars, nil
}
