package agents

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProjectAgentCard(t *testing.T) {
	iface := &models.WorkspaceInterface{
		ID:                 uuid.New(),
		WorkspaceID:        uuid.New(),
		BlueprintVersionID: uuid.New(),
		Slug:               "test-agent",
		Name:               "Test Agent",
		Description:        "A test agent interface",
		Status:             "active",
		InvocationMode:     "sync",
		ExposurePolicy:     "org",
		InputSchema:        json.RawMessage(`{"type":"object"}`),
		OutputSchema:       json.RawMessage(`{"type":"string"}`),
		CreatedAt:          time.Now(),
		UpdatedAt:          time.Now(),
		BlueprintName:      "My Blueprint",
		BlueprintSlug:      "my-bp",
		WorkspaceName:      "Engineering",
	}

	card := ProjectAgentCard(iface, "http://localhost:8080")

	assert.Equal(t, "Test Agent", card.Name)
	assert.Equal(t, "A test agent interface", card.Description)
	assert.NotNil(t, card.Skills)
}

func TestProjectAgentCard_MinimalInterface(t *testing.T) {
	iface := &models.WorkspaceInterface{
		ID:             uuid.New(),
		WorkspaceID:    uuid.New(),
		Slug:           "minimal",
		Name:           "Minimal",
		InvocationMode: "async",
		ExposurePolicy: "private",
	}

	card := ProjectAgentCard(iface, "http://localhost:8080")

	require.NotNil(t, card)
	assert.Equal(t, "Minimal", card.Name)
}
