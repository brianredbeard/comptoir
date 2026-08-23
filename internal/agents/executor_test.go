package agents

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLLMExecutor_ResolveModel_NoModelSpecified(t *testing.T) {
	executor := NewLLMExecutor(nil, nil, nil, nil, nil, nil, nil, nil)

	execCtx := &ExecutionContext{
		Install: &models.AgentInstall{
			Overrides: json.RawMessage(`{}`),
		},
		Manifest: &models.BlueprintManifest{
			// No execution contract
		},
	}

	modelID, err := executor.resolveModel(context.Background(), execCtx)
	require.Error(t, err)
	assert.Equal(t, "", modelID)
	assert.Contains(t, err.Error(), "no model specified")
}

func TestLLMExecutor_ResolveModel_FromOverrides(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	agentStore := &Store{pool: mock}
	executor := NewLLMExecutor(nil, nil, nil, agentStore, nil, nil, nil, nil)

	overrides := models.InstallOverrides{
		ModelFamily: "openai/gpt-4o",
	}
	overridesJSON, _ := json.Marshal(overrides)

	execCtx := &ExecutionContext{
		Install: &models.AgentInstall{
			Overrides: overridesJSON,
		},
		Manifest: &models.BlueprintManifest{},
	}

	modelID, err := executor.resolveModel(context.Background(), execCtx)
	require.NoError(t, err)
	assert.Equal(t, "openai/gpt-4o", modelID)
}

func TestLLMExecutor_ResolveModel_FromManifest(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	agentStore := &Store{pool: mock}
	executor := NewLLMExecutor(nil, nil, nil, agentStore, nil, nil, nil, nil)

	execCtx := &ExecutionContext{
		Install: &models.AgentInstall{
			Overrides: json.RawMessage(`{}`),
		},
		Manifest: &models.BlueprintManifest{
			ExecutionContract: &models.ExecutionContract{
				ModelFamilies: []string{"anthropic/claude-3-5-sonnet"},
			},
		},
	}

	modelID, err := executor.resolveModel(context.Background(), execCtx)
	require.NoError(t, err)
	assert.Equal(t, "anthropic/claude-3-5-sonnet", modelID)
}

func TestLLMExecutor_BuildPrompt_SystemMessage(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	agentStore := &Store{pool: mock}
	executor := NewLLMExecutor(nil, nil, nil, agentStore, nil, nil, nil, nil)

	run := &models.AgentRun{
		WorkspaceID: uuid.New(),
		TriggerType: "manual",
	}

	execCtx := &ExecutionContext{
		Manifest: &models.BlueprintManifest{
			Instructions: "You are a helpful assistant",
		},
	}

	messages, err := executor.buildPrompt(context.Background(), run, execCtx)
	require.NoError(t, err)
	require.Len(t, messages, 2)
	assert.Equal(t, "system", messages[0].Role)
	assert.Equal(t, "You are a helpful assistant", messages[0].Content)
	assert.Equal(t, "user", messages[1].Role, "manual runs should have a fallback user message")
}

func TestLLMExecutor_CountToolIterations(t *testing.T) {
	events := []models.RunEventEntry{
		{Status: "tool_call", Timestamp: time.Now()},
		{Status: "tool_result", Timestamp: time.Now()},
		{Status: "tool_call", Timestamp: time.Now()},
		{Status: "tool_result", Timestamp: time.Now()},
		{Status: "warning", Timestamp: time.Now()},
	}

	count := countToolIterations(events)
	assert.Equal(t, 2, count, "Should count only tool_call events")
}

