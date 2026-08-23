//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/internal/admin"
	"github.com/redhat/chatplatform/internal/agents"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/mcp"
	"github.com/redhat/chatplatform/internal/mcpctrl"
	"github.com/redhat/chatplatform/internal/platform/llm"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/redhat/chatplatform/test/integration/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// startTestEngine bootstraps a real execution engine with all real dependencies.
// Returns the engine and a cleanup function.
func startTestEngine(t *testing.T, ctx context.Context, pool *pgxpool.Pool) (*agents.Engine, func()) {
	t.Helper()

	// Ensure encryption key is set for provider credential decryption
	if cfg.EncryptionKey != "" {
		os.Setenv("CHATPLATFORM_ENCRYPTION_KEY", cfg.EncryptionKey)
	}

	agentStore := agents.NewStore(pool)
	mcpStore := mcpctrl.NewStore(pool)
	modelStore := admin.NewModelStore(pool)
	providerRegistry := llm.NewRegistry(pool, nil) // nil vault — falls back to encrypted DB creds
	sessionFactory := mcp.NewSessionFactory(nil, nil) // nil vault, no allowed hosts — MCP tools not needed for basic execution

	checker, err := rebac.NewClient(cfg.SpiceDBEndpoint, cfg.SpiceDBToken, cfg.SpiceDBInsecure)
	require.NoError(t, err, "failed to create SpiceDB client for engine")

	// Create audit logger for test engine
	auditStore := audit.NewStore(pool)
	auditLogger := audit.NewLogger(auditStore, 1000)

	engine := agents.NewEngine(agents.EngineConfig{
		Store:            agentStore,
		MCPStore:         mcpStore,
		ProviderRegistry: providerRegistry,
		SessionFactory:   sessionFactory,
		ModelStore:       modelStore,
		Checker:          checker,
		AuditLogger:      auditLogger,
		MaxWorkers:       2,
		PollInterval:     1 * time.Second,
		ClaimBatchSize:   5,
	})
	engine.Start(ctx)

	return engine, func() { engine.Stop() }
}

// pollRunUntilTerminal polls until the run reaches completed or failed, or ctx expires.
func pollRunUntilTerminal(t *testing.T, ctx context.Context, store *agents.Store, workspaceID, runID uuid.UUID) (*models.AgentRun, error) {
	t.Helper()

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			run, _ := store.GetRun(context.Background(), workspaceID, runID)
			if run != nil {
				return run, fmt.Errorf("timed out waiting for terminal state (current: %s)", run.Status)
			}
			return nil, fmt.Errorf("timed out waiting for terminal state (run not found)")
		case <-ticker.C:
			run, err := store.GetRun(context.Background(), workspaceID, runID)
			if err != nil {
				return nil, fmt.Errorf("poll run: %w", err)
			}
			if run == nil {
				return nil, fmt.Errorf("run disappeared during polling")
			}
			if run.Status == "completed" || run.Status == "failed" {
				return run, nil
			}
		}
	}
}

// requireDB connects to the database and skips the test if unavailable.
func requireDB(t *testing.T, ctx context.Context) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(ctx, cfg.dbConnString())
	if err != nil {
		t.Skipf("Database not available: %v", err)
	}
	// Ping to verify credentials and connectivity (pgxpool.New is lazy)
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Skipf("Database not available: %v", err)
	}
	return pool
}

// TestExecutionFixturePreflight validates that the fixture helper creates all required records.
func TestExecutionFixturePreflight(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool := requireDB(t, ctx)
	defer pool.Close()

	fixture := fixtures.CreateExecutionFixture(t, ctx, pool, "")

	assert.NotEqual(t, fixture.PublisherWorkspaceID, fixture.ConsumerWorkspaceID, "publisher and consumer should be different")
	assert.Equal(t, fixture.ConsumerWorkspaceID, fixture.Install.WorkspaceID, "install should be in consumer workspace")
	assert.Equal(t, fixture.ConsumerWorkspaceID, fixture.Run.WorkspaceID, "run should be in consumer workspace")
	assert.Equal(t, fixture.ConsumerWorkspaceID, fixture.Run.BillingWorkspaceID, "billing should be to consumer")
	assert.Equal(t, "pending", fixture.Run.Status, "run should start pending")
}

// TestAgentExecutionE2E_Success validates that a manual run completes successfully
// and persists correct artifacts when executed against a real provider.
func TestAgentExecutionE2E_Success(t *testing.T) {
	modelID := requireExecutionProvider(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pool := requireDB(t, ctx)
	defer pool.Close()

	fixture := fixtures.CreateExecutionFixture(t, ctx, pool, modelID)
	store := agents.NewStore(pool)

	_, cleanup := startTestEngine(t, ctx, pool)
	defer cleanup()

	run, err := pollRunUntilTerminal(t, ctx, store, fixture.ConsumerWorkspaceID, fixture.RunID)
	require.NoError(t, err, "run did not reach terminal state")

	if run.Status == "failed" && run.ErrorMessage != nil {
		t.Logf("Run failed with error: %s", *run.ErrorMessage)
	}
	assert.Equal(t, "completed", run.Status, "run should complete successfully")
	assert.NotNil(t, run.StartedAt, "started_at should be set")
	assert.NotNil(t, run.CompletedAt, "completed_at should be set")

	require.NotEmpty(t, run.Artifacts, "artifacts should be non-empty")
	var artifacts map[string]interface{}
	err = json.Unmarshal(run.Artifacts, &artifacts)
	require.NoError(t, err, "artifacts should be valid JSON")
	assert.NotEmpty(t, artifacts["content"], "artifacts.content should be non-empty")
	assert.NotEmpty(t, artifacts["model"], "artifacts.model should be non-empty")
	assert.Contains(t, artifacts, "iterations", "artifacts should have iterations key")

	assert.Equal(t, fixture.ConsumerWorkspaceID, run.BillingWorkspaceID, "billing should be attributed to consumer workspace")
}

// TestAgentExecutionE2E_ConsumerWorkspaceAttribution validates that execution
// remains local to the consumer workspace.
func TestAgentExecutionE2E_ConsumerWorkspaceAttribution(t *testing.T) {
	modelID := requireExecutionProvider(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pool := requireDB(t, ctx)
	defer pool.Close()

	fixture := fixtures.CreateExecutionFixture(t, ctx, pool, modelID)
	store := agents.NewStore(pool)

	_, cleanup := startTestEngine(t, ctx, pool)
	defer cleanup()

	run, err := pollRunUntilTerminal(t, ctx, store, fixture.ConsumerWorkspaceID, fixture.RunID)
	require.NoError(t, err, "run did not reach terminal state")

	assert.NotEqual(t, fixture.PublisherWorkspaceID, fixture.ConsumerWorkspaceID, "publisher and consumer should be different")
	assert.Equal(t, fixture.ConsumerWorkspaceID, run.WorkspaceID, "run workspace should be consumer")
	assert.Equal(t, fixture.ConsumerWorkspaceID, run.BillingWorkspaceID, "billing should be to consumer, not publisher")

	install, err := store.GetInstall(ctx, fixture.ConsumerWorkspaceID, fixture.InstallID)
	require.NoError(t, err, "failed to get install")
	require.NotNil(t, install, "install should exist")
	assert.Equal(t, fixture.ConsumerWorkspaceID, install.WorkspaceID, "install should be in consumer workspace")

	publisherRuns, err := store.ListRunsByWorkspace(ctx, fixture.PublisherWorkspaceID, &fixture.InstallID, "")
	require.NoError(t, err)
	assert.Empty(t, publisherRuns, "publisher workspace should not have run records for consumer's install")
}

// TestAgentExecutionE2E_InvalidContextFails validates that the engine fails
// broken run context cleanly instead of hanging or crashing.
func TestAgentExecutionE2E_InvalidContextFails(t *testing.T) {
	// No provider required — this tests failure paths, not real execution
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	pool := requireDB(t, ctx)
	defer pool.Close()

	fixture := fixtures.CreateExecutionFixture(t, ctx, pool, "")
	store := agents.NewStore(pool)

	// Orphan the install by NULLing its blueprint_version_id
	_, err := pool.Exec(ctx, `UPDATE agent_installs SET blueprint_version_id = NULL WHERE id = $1`, fixture.InstallID)
	require.NoError(t, err, "failed to orphan install")

	_, cleanup := startTestEngine(t, ctx, pool)
	defer cleanup()

	run, err := pollRunUntilTerminal(t, ctx, store, fixture.ConsumerWorkspaceID, fixture.RunID)
	require.NoError(t, err, "run did not reach terminal state")

	assert.Equal(t, "failed", run.Status, "orphaned install should cause run failure")
	assert.NotNil(t, run.ErrorMessage, "error_message should be populated")
	assert.NotEmpty(t, *run.ErrorMessage, "error_message should describe the failure")
	assert.Contains(t, *run.ErrorMessage, "install", "error message should mention install-related failure")

	var events []models.RunEventEntry
	err = json.Unmarshal(run.EventHistory, &events)
	require.NoError(t, err, "event_history should be valid JSON")
	assert.Greater(t, len(events), 1, "event history should contain more than just the creation event")

	lastEvent := events[len(events)-1]
	assert.Equal(t, "failed", lastEvent.Status, "last event should be a failure")
}
