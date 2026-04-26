//go:build integration

package fixtures

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/internal/agents"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/require"
)

// ExecutionFixture contains all IDs and resources for a testable automation execution graph
type ExecutionFixture struct {
	PublisherWorkspaceID uuid.UUID
	ConsumerWorkspaceID  uuid.UUID
	BlueprintID          uuid.UUID
	VersionID            uuid.UUID
	InstallID            uuid.UUID
	RunID                uuid.UUID
	UserID               uuid.UUID

	// Full models for assertion convenience
	Blueprint *models.AgentBlueprint
	Version   *models.AgentBlueprintVersion
	Install   *models.AgentInstall
	Run       *models.AgentRun
}

// CreateExecutionFixture provisions a complete automation graph for testing:
// publisher workspace → blueprint → version → install in consumer workspace → manual run.
// modelID is an optional fully-qualified model ID (e.g., "gemini/gemini-2.5-flash");
// if empty, the install uses no model override and the executor will try to auto-resolve.
//
// Cleanup: Tests use unique UUIDs and run against isolated test databases.
// No explicit cleanup needed — integration tests run in temporary schemas or dedicated test DB instances.
func CreateExecutionFixture(t *testing.T, ctx context.Context, pool *pgxpool.Pool, modelID string) *ExecutionFixture {
	t.Helper()

	store := agents.NewStore(pool)
	userID := uuid.New()

	// Create test user (required for workspace owner_id foreign key)
	testEmail := fmt.Sprintf("test-%s@example.com", userID.String()[:8])
	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, keycloak_sub, email, display_name, status, created_at, last_login_at)
		VALUES ($1, $2, $3, $4, $5, NOW(), NOW())
		ON CONFLICT (keycloak_sub) DO NOTHING
	`, userID, fmt.Sprintf("test|%s", userID), testEmail, "Test User", "active")
	require.NoError(t, err, "failed to create test user")

	// Create publisher workspace
	publisherWsID := uuid.New()
	_, err = pool.Exec(ctx, `
		INSERT INTO workspaces (id, name, description, owner_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, NOW(), NOW())
	`, publisherWsID, "Publisher Workspace", "For testing automation fixtures", userID)
	require.NoError(t, err, "failed to create publisher workspace")

	// Create consumer workspace (different from publisher)
	consumerWsID := uuid.New()
	_, err = pool.Exec(ctx, `
		INSERT INTO workspaces (id, name, description, owner_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, NOW(), NOW())
	`, consumerWsID, "Consumer Workspace", "For testing cross-workspace installs", userID)
	require.NoError(t, err, "failed to create consumer workspace")

	// Create blueprint in publisher workspace
	blueprint := &models.AgentBlueprint{
		ID:          uuid.New(),
		WorkspaceID: publisherWsID,
		Slug:        fmt.Sprintf("test-blueprint-%s", uuid.New().String()[:8]),
		Name:        "Test Blueprint",
		Description: "Integration test automation",
		Status:      "draft",
		Visibility:  "org",
		CreatedBy:   &userID,
	}
	err = store.CreateBlueprint(ctx, blueprint)
	require.NoError(t, err, "failed to create blueprint")

	// Create blueprint version with deterministic manifest
	manifest := models.BlueprintManifest{
		Instructions: "You are a test automation. Respond with a JSON object containing: {\"status\": \"success\", \"message\": \"Test completed\"}",
	}
	manifestBytes, err := json.Marshal(manifest)
	require.NoError(t, err, "failed to marshal manifest")

	version := &models.AgentBlueprintVersion{
		ID:          uuid.New(),
		BlueprintID: blueprint.ID,
		Version:     "1.0.0",
		Manifest:    manifestBytes,
		CreatedBy:   &userID,
	}
	err = store.CreateVersion(ctx, publisherWsID, version)
	require.NoError(t, err, "failed to create blueprint version")

	// Create install in consumer workspace with optional model override
	var installOverrides json.RawMessage
	if modelID != "" {
		overridesBytes, jsonErr := json.Marshal(models.InstallOverrides{ModelFamily: modelID})
		require.NoError(t, jsonErr, "failed to marshal install overrides")
		installOverrides = overridesBytes
	}

	install := &models.AgentInstall{
		ID:                 uuid.New(),
		WorkspaceID:        consumerWsID,
		BlueprintID:        &blueprint.ID,
		BlueprintVersionID: &version.ID,
		DisplayName:        "Test Install",
		Status:             "active",
		UpdateChannel:      "pinned",
		Overrides:          installOverrides,
		CreatedBy:          &userID,
	}
	err = store.CreateInstall(ctx, install)
	require.NoError(t, err, "failed to create install")

	// Create manual run for the install
	run := &models.AgentRun{
		ID:                 uuid.New(),
		WorkspaceID:        consumerWsID,
		InstallID:          &install.ID,
		Status:             "pending",
		TriggerType:        "manual",
		InitiatedBy:        &userID,
		BillingWorkspaceID: consumerWsID,
		EventHistory:       json.RawMessage("[]"),
	}
	err = store.CreateRun(ctx, run)
	require.NoError(t, err, "failed to create run")

	return &ExecutionFixture{
		PublisherWorkspaceID: publisherWsID,
		ConsumerWorkspaceID:  consumerWsID,
		BlueprintID:          blueprint.ID,
		VersionID:            version.ID,
		InstallID:            install.ID,
		RunID:                run.ID,
		UserID:               userID,
		Blueprint:            blueprint,
		Version:              version,
		Install:              install,
		Run:                  run,
	}
}

// CreateMultipleRuns creates N pending runs for the given fixture's install.
// Returns slice of run IDs in creation order.
func CreateMultipleRuns(t *testing.T, ctx context.Context, pool *pgxpool.Pool, fixture *MCPHarnessFixture, count int) []uuid.UUID {
	t.Helper()

	store := agents.NewStore(pool)
	runIDs := make([]uuid.UUID, count)

	for i := 0; i < count; i++ {
		run := &models.AgentRun{
			ID:                 uuid.New(),
			WorkspaceID:        fixture.ConsumerWorkspaceID,
			InstallID:          &fixture.InstallID,
			Status:             "pending",
			TriggerType:        "manual",
			InitiatedBy:        &fixture.UserID,
			BillingWorkspaceID: fixture.ConsumerWorkspaceID,
			EventHistory:       json.RawMessage("[]"),
		}
		err := store.CreateRun(ctx, run)
		require.NoError(t, err, "failed to create run %d", i)
		runIDs[i] = run.ID
	}

	return runIDs
}

// StartTestEngine creates and starts an execution engine with configurable worker count.
// Uses NoOpExecutor that immediately completes runs for fast deterministic testing.
// Caller must call engine.Stop() when done (typically via defer).
func StartTestEngine(t *testing.T, ctx context.Context, pool *pgxpool.Pool, maxWorkers int) *agents.Engine {
	t.Helper()

	store := agents.NewStore(pool)

	// Create a no-op executor that immediately succeeds
	executor := &noOpExecutor{store: store}

	cfg := agents.EngineConfig{
		Store:          store,
		MaxWorkers:     maxWorkers,
		PollInterval:   100 * time.Millisecond, // Fast polling for tests
		ClaimBatchSize: maxWorkers,
	}

	engine := agents.NewEngineWithExecutor(cfg, executor)
	engine.Start(ctx)

	return engine
}

// noOpExecutor is a test executor that immediately completes runs successfully
type noOpExecutor struct {
	store *agents.Store
}

func (e *noOpExecutor) Execute(ctx context.Context, run *models.AgentRun, execCtx *agents.ExecutionContext) error {
	// Simulate minimal work to allow cancellation tests to catch running state
	select {
	case <-ctx.Done():
		// Context cancelled — fail the run
		bgCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		e.store.FailRun(bgCtx, run.WorkspaceID, run.ID, ctx.Err().Error())
		return ctx.Err()
	case <-time.After(50 * time.Millisecond):
		// Success — complete the run
		e.store.CompleteRun(ctx, run.WorkspaceID, run.ID, json.RawMessage("{}"))
		return nil
	}
}

// StartSlowEngine creates and starts an execution engine with a slow executor.
// The slow executor sleeps for the given duration, respecting cancellation.
// Useful for testing cancellation and timeout scenarios.
func StartSlowEngine(t *testing.T, ctx context.Context, pool *pgxpool.Pool, executionDelay time.Duration) *agents.Engine {
	t.Helper()

	store := agents.NewStore(pool)
	executor := &slowExecutor{delay: executionDelay, store: store}

	cfg := agents.EngineConfig{
		Store:          store,
		MaxWorkers:     2,
		PollInterval:   100 * time.Millisecond,
		ClaimBatchSize: 2,
	}

	engine := agents.NewEngineWithExecutor(cfg, executor)
	engine.Start(ctx)

	return engine
}

// slowExecutor is a test executor that sleeps for a configurable duration
type slowExecutor struct {
	delay time.Duration
	store *agents.Store
}

func (e *slowExecutor) Execute(ctx context.Context, run *models.AgentRun, execCtx *agents.ExecutionContext) error {
	select {
	case <-ctx.Done():
		// Context cancelled — fail the run
		bgCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		e.store.FailRun(bgCtx, run.WorkspaceID, run.ID, ctx.Err().Error())
		return ctx.Err()
	case <-time.After(e.delay):
		// Success — complete the run
		e.store.CompleteRun(ctx, run.WorkspaceID, run.ID, json.RawMessage("{}"))
		return nil
	}
}

// StartEngineWithTimeout creates an engine with configurable timeout and execution delay.
// The engine will fail runs that exceed the timeout duration.
// executionDelay should be > timeout to trigger timeout behavior.
func StartEngineWithTimeout(t *testing.T, ctx context.Context, pool *pgxpool.Pool, timeout, executionDelay time.Duration) *agents.Engine {
	t.Helper()

	store := agents.NewStore(pool)
	baseExecutor := &slowExecutor{delay: executionDelay, store: store}
	executor := &timeoutExecutor{
		inner:   baseExecutor,
		timeout: timeout,
		store:   store,
	}

	cfg := agents.EngineConfig{
		Store:          store,
		MaxWorkers:     2,
		PollInterval:   100 * time.Millisecond,
		ClaimBatchSize: 2,
	}

	engine := agents.NewEngineWithExecutor(cfg, executor)
	engine.Start(ctx)

	return engine
}

// timeoutExecutor wraps an executor with configurable timeout
type timeoutExecutor struct {
	inner   agents.Executor
	timeout time.Duration
	store   *agents.Store
}

func (e *timeoutExecutor) Execute(ctx context.Context, run *models.AgentRun, execCtx *agents.ExecutionContext) error {
	timeoutCtx, cancel := context.WithTimeout(ctx, e.timeout)
	defer cancel()
	err := e.inner.Execute(timeoutCtx, run, execCtx)
	// If timeout, the inner executor already called FailRun via context cancellation path
	return err
}
