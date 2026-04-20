package prompts

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGenerateCommand_FromName(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"simple", "Code Review", "code-review"},
		{"with spaces", "SQL Helper Tool", "sql-helper-tool"},
		{"with special chars", "Bug Report (Internal)", "bug-report-internal"},
		{"already lowercase", "test-command", "test-command"},
		{"mixed case", "TestCommand", "testcommand"},
		{"truncates long", "This Is A Very Long Command Name That Exceeds Limit", "this-is-a-very-long-command-name"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := generateCommand(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestValidateCommand(t *testing.T) {
	tests := []struct {
		name    string
		command string
		wantErr bool
	}{
		{"valid simple", "review", false},
		{"valid with hyphens", "code-review", false},
		{"valid with numbers", "bug-report-2024", false},
		{"invalid uppercase", "Review", true},
		{"invalid starts with number", "1review", true},
		{"invalid special chars", "review!", true},
		{"invalid space", "code review", true},
		{"invalid empty", "", true},
		{"invalid too long", "this-is-a-very-long-command-that-exceeds-the-32-character-limit-maximum", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(tt.command)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestValidateVariables(t *testing.T) {
	tests := []struct {
		name    string
		vars    []PromptVariable
		wantErr bool
	}{
		{
			"valid text variable",
			[]PromptVariable{{Name: "title", Type: "text"}},
			false,
		},
		{
			"valid select with options",
			[]PromptVariable{{Name: "level", Type: "select", Options: []string{"low", "high"}}},
			false,
		},
		{
			"valid all types",
			[]PromptVariable{
				{Name: "text_var", Type: "text"},
				{Name: "textarea_var", Type: "textarea"},
				{Name: "select_var", Type: "select", Options: []string{"a", "b"}},
				{Name: "number_var", Type: "number"},
				{Name: "date_var", Type: "date"},
			},
			false,
		},
		{
			"invalid empty name",
			[]PromptVariable{{Name: "", Type: "text"}},
			true,
		},
		{
			"invalid unknown type",
			[]PromptVariable{{Name: "var", Type: "unknown"}},
			true,
		},
		{
			"invalid select without options",
			[]PromptVariable{{Name: "level", Type: "select"}},
			true,
		},
		{
			"invalid select with empty options",
			[]PromptVariable{{Name: "level", Type: "select", Options: []string{}}},
			true,
		},
		{
			"invalid duplicate names",
			[]PromptVariable{
				{Name: "title", Type: "text"},
				{Name: "title", Type: "textarea"},
			},
			true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateVariables(tt.vars)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
