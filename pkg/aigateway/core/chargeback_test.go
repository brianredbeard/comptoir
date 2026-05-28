package core

import (
	"strings"
	"testing"
)

func TestValidateChargebackTags_Valid(t *testing.T) {
	tests := []struct {
		name string
		tags []string
	}{
		{
			name: "empty tags",
			tags: []string{},
		},
		{
			name: "single valid tag",
			tags: []string{"team:ml-platform"},
		},
		{
			name: "multiple valid tags",
			tags: []string{"team:ml-platform", "project:rag-pipeline", "env:prod"},
		},
		{
			name: "tags with various allowed characters",
			tags: []string{"a-b_c.d:e/f", "123:456"},
		},
		{
			name: "max tags (20)",
			tags: make([]string, 20),
		},
		{
			name: "max length tag (128)",
			tags: []string{strings.Repeat("a", 128)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Fill max tags test
			if tt.name == "max tags (20)" {
				for i := 0; i < 20; i++ {
					tt.tags[i] = "tag:value"
				}
			}

			err := ValidateChargebackTags(tt.tags)
			if err != nil {
				t.Errorf("expected no error, got: %v", err)
			}
		})
	}
}

func TestValidateChargebackTags_Invalid(t *testing.T) {
	tests := []struct {
		name    string
		tags    []string
		wantErr string
	}{
		{
			name:    "too many tags (21)",
			tags:    make([]string, 21),
			wantErr: "too many chargeback tags",
		},
		{
			name:    "tag too long (129 chars)",
			tags:    []string{strings.Repeat("a", 129)},
			wantErr: "exceeds 128 characters",
		},
		{
			name:    "empty tag",
			tags:    []string{"team:ml", ""},
			wantErr: "is empty",
		},
		{
			name:    "tag with spaces",
			tags:    []string{"team: ml platform"},
			wantErr: "invalid characters",
		},
		{
			name:    "tag with special characters",
			tags:    []string{"team:ml@platform"},
			wantErr: "invalid characters",
		},
		{
			name:    "tag with unicode",
			tags:    []string{"team:ml™"},
			wantErr: "invalid characters",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Fill too-many-tags test
			if tt.name == "too many tags (21)" {
				for i := 0; i < 21; i++ {
					tt.tags[i] = "tag:value"
				}
			}

			err := ValidateChargebackTags(tt.tags)
			if err == nil {
				t.Error("expected error, got nil")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want substring %q", err, tt.wantErr)
			}
		})
	}
}
