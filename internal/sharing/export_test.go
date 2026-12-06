package sharing

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExportMarkdown(t *testing.T) {
	conv := &models.Conversation{
		ID:      uuid.New(),
		Title:   "Test Conversation",
		ModelID: "gpt-4",
	}

	messages := []*models.Message{
		{ID: uuid.New(), Role: "user", Content: "Hello", CreatedAt: time.Now()},
		{ID: uuid.New(), Role: "assistant", Content: "Hi there", ModelID: "gpt-4", CreatedAt: time.Now()},
	}

	output, err := ExportMarkdown(conv, messages)
	require.NoError(t, err)

	assert.Contains(t, output, "# Test Conversation")
	assert.Contains(t, output, "## User")
	assert.Contains(t, output, "Hello")
	assert.Contains(t, output, "## AI (gpt-4)")
	assert.Contains(t, output, "Hi there")
}

func TestExportJSON(t *testing.T) {
	conv := &models.Conversation{
		ID:      uuid.New(),
		Title:   "Test Conversation",
		ModelID: "gpt-4",
	}

	messages := []*models.Message{
		{ID: uuid.New(), Role: "user", Content: "Hello", CreatedAt: time.Now()},
		{ID: uuid.New(), Role: "assistant", Content: "Hi there", ModelID: "gpt-4", CreatedAt: time.Now()},
	}

	output, err := ExportJSON(conv, messages)
	require.NoError(t, err)

	assert.True(t, strings.HasPrefix(output, "{"))
	assert.Contains(t, output, "conversation")
	assert.Contains(t, output, "messages")
	assert.Contains(t, output, "Test Conversation")
}

func TestExportPDF(t *testing.T) {
	conv := &models.Conversation{
		ID:      uuid.New(),
		Title:   "Test Conversation",
		ModelID: "gpt-4",
	}

	messages := []*models.Message{
		{ID: uuid.New(), Role: "user", Content: "Hello", CreatedAt: time.Now()},
		{ID: uuid.New(), Role: "assistant", Content: "Hi there", ModelID: "gpt-4", CreatedAt: time.Now()},
	}

	output, err := ExportPDF(conv, messages)
	require.NoError(t, err)

	// PDF starts with "%PDF-" header
	assert.True(t, strings.HasPrefix(string(output), "%PDF-"))
	assert.Greater(t, len(output), 100) // Basic sanity check
}

func TestExportJSON_MinimizesConversation(t *testing.T) {
	wsID, ownerID := uuid.New(), uuid.New()
	conv := &models.Conversation{
		ID: uuid.New(), Title: "Export", ModelID: "gpt-4",
		SystemPrompt: "SECRET-SYSTEM-PROMPT",
		WorkspaceID:  &wsID,
		OwnerID:      ownerID,
		Metadata:     []byte(`{"internal":"metadata"}`),
	}
	out, err := ExportJSON(conv, nil)
	require.NoError(t, err)
	assert.NotContains(t, out, "SECRET-SYSTEM-PROMPT")
	assert.NotContains(t, out, "system_prompt")
	assert.NotContains(t, out, wsID.String())
	assert.NotContains(t, out, "owner_id")
}
