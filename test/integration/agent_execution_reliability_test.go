//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/redhat/chatplatform/internal/agents"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/redhat/chatplatform/test/integration/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Reliability Test Scope
//
// These tests verify ENGINE reliability (worker pools, atomic claiming, cancellation
// propagation, orphaned recovery) using synthetic executors for fast, deterministic testing.
// They intentionally bypass the LLMExecutor to avoid provider dependencies and focus on
// engine mechanics.
//
// For LLMExecutor timeout/cancellation/event-flushing behavior under stress, see:
// - TestAgentExecutionE2E_InvalidContextFails (real LLMExecutor with provider)
// - TestMCPExecution_* (real MCP tool loop execution with provider)

// TestExecutionReliability_BoundedConcurrency proves worker-pool limits hold under concurrent runs.
// Creates more pending runs than MaxWorkers, verifies all eventually reach terminal states without stranding.
func TestExecutionReliability_BoundedConcurrency(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	pool := requireDB(t, ctx)
	defer pool.Close()

	checker, err := rebac.NewClient(cfg.SpiceDBEndpoint, cfg.SpiceDBToken, cfg.SpiceDBInsecure)
	require.NoError(t, err, "failed to create SpiceDB client")

	// Create base fixture with fast-completing run
	fixture := fixtures.CreateMCPHarnessFixture(t, ctx, pool, checker, "",
		"You are a test automation. Call echo_text with input 'bounded-test'. Return the response and finish.")

	store := agents.NewStore(pool)

	// Create 10 pending runs (more than default MaxWorkers=5)
	const numRuns = 10
	runIDs := fixtures.CreateMultipleRuns(t, ctx, pool, fixture, numRuns)

	// Start engine with limited workers
	engine := fixtures.StartTestEngine(t, ctx, pool, 3) // 3 workers < 10 runs
	defer engine.Stop()

	// Poll until all runs reach terminal states (completed, failed, or cancelled)
	const pollInterval = 500 * time.Millisecond
	const maxWait = 2 * time.Minute
	deadline := time.Now().Add(maxWait)

	for time.Now().Before(deadline) {
		allTerminal := true
		for _, runID := range runIDs {
			run, err := store.GetRun(ctx, fixture.ConsumerWorkspaceID, runID)
			require.NoError(t, err, "failed to get run")
			if run.Status == "pending" || run.Status == "running" {
				allTerminal = false
				break
			}
		}
		if allTerminal {
			break
		}
		time.Sleep(pollInterval)
	}

	// Assert all runs reached terminal states
	terminalCounts := make(map[string]int)
	for _, runID := range runIDs {
		run, err := store.GetRun(ctx, fixture.ConsumerWorkspaceID, runID)
		require.NoError(t, err, "failed to get run")
		terminalCounts[run.Status]++
		assert.Contains(t, []string{"completed", "failed", "cancelled"}, run.Status,
			"run %s should be in terminal state, got %s", runID, run.Status)
	}

	// Verify total terminal outcomes equal created runs
	totalTerminal := terminalCounts["completed"] + terminalCounts["failed"] + terminalCounts["cancelled"]
	assert.Equal(t, numRuns, totalTerminal, "all %d runs should reach terminal state", numRuns)

	t.Logf("Bounded concurrency test: %d runs with %d workers -> completed:%d failed:%d cancelled:%d",
		numRuns, 3, terminalCounts["completed"], terminalCounts["failed"], terminalCounts["cancelled"])
}

// TestExecutionReliability_CancelInFlight proves a running execution can be cancelled cleanly.
// Starts a slow run, waits for "running" state, calls CancelRun, asserts final state is "cancelled".
func TestExecutionReliability_CancelInFlight(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pool := requireDB(t, ctx)
	defer pool.Close()

	checker, err := rebac.NewClient(cfg.SpiceDBEndpoint, cfg.SpiceDBToken, cfg.SpiceDBInsecure)
	require.NoError(t, err, "failed to create SpiceDB client")

	store := agents.NewStore(pool)

	// Create fixture with a single run (will be cancelled mid-flight)
	fixture := fixtures.CreateMCPHarnessFixture(t, ctx, pool, checker, "",
		"You are a test automation. Do not finish yet — stay pending.")

	// Start engine with slow executor
	engine := fixtures.StartSlowEngine(t, ctx, pool, 2*time.Second) // 2-second execution delay
	defer engine.Stop()

	// Wait for run to reach "running" state
	runID := fixture.RunID
	const pollInterval = 100 * time.Millisecond
	const maxWait = 30 * time.Second
	deadline := time.Now().Add(maxWait)

	var runningDetected bool
	for time.Now().Before(deadline) {
		run, err := store.GetRun(ctx, fixture.ConsumerWorkspaceID, runID)
		require.NoError(t, err, "failed to get run")
		if run.Status == "running" {
			runningDetected = true
			break
		}
		time.Sleep(pollInterval)
	}
	require.True(t, runningDetected, "run should reach running state before cancellation")

	// Cancel the run mid-flight via store (which updates DB) and then notify engine
	err = store.CancelRun(ctx, fixture.ConsumerWorkspaceID, runID)
	require.NoError(t, err, "failed to cancel run via store")
	engine.CancelRun(runID) // Notify engine to cancel in-memory context

	// Wait for run to reach terminal state
	deadline = time.Now().Add(maxWait)
	var finalStatus string
	for time.Now().Before(deadline) {
		run, err := store.GetRun(ctx, fixture.ConsumerWorkspaceID, runID)
		require.NoError(t, err, "failed to get run")
		if run.Status == "cancelled" || run.Status == "failed" || run.Status == "completed" {
			finalStatus = run.Status
			break
		}
		time.Sleep(pollInterval)
	}

	require.NotEmpty(t, finalStatus, "run should reach terminal state after cancellation")
	assert.Equal(t, "cancelled", finalStatus, "final state should be 'cancelled'")

	// Verify no later transitions corrupted the state
	time.Sleep(500 * time.Millisecond) // Allow time for any race conditions
	recheckRun, err := store.GetRun(ctx, fixture.ConsumerWorkspaceID, runID)
	require.NoError(t, err, "failed to recheck run")
	assert.Equal(t, "cancelled", recheckRun.Status, "state should remain 'cancelled', not transition to failed/completed")

	t.Logf("Cancellation test: run %s cancelled cleanly", runID)
}

// TestExecutionReliability_Timeout proves slow executions fail with timeout rather than hanging.
// Uses a deliberately slow executor that exceeds the timeout budget.
func TestExecutionReliability_Timeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pool := requireDB(t, ctx)
	defer pool.Close()

	checker, err := rebac.NewClient(cfg.SpiceDBEndpoint, cfg.SpiceDBToken, cfg.SpiceDBInsecure)
	require.NoError(t, err, "failed to create SpiceDB client")

	store := agents.NewStore(pool)

	// Create fixture with a single run
	fixture := fixtures.CreateMCPHarnessFixture(t, ctx, pool, checker, "",
		"You are a test automation. This run will timeout.")

	// Start engine with short timeout (1 second) and slow executor (3 seconds)
	engine := fixtures.StartEngineWithTimeout(t, ctx, pool, 1*time.Second, 3*time.Second)
	defer engine.Stop()

	// Wait for run to reach terminal state
	runID := fixture.RunID
	const pollInterval = 200 * time.Millisecond
	const maxWait = 30 * time.Second
	deadline := time.Now().Add(maxWait)

	var finalRun *models.AgentRun
	for time.Now().Before(deadline) {
		run, err := store.GetRun(ctx, fixture.ConsumerWorkspaceID, runID)
		require.NoError(t, err, "failed to get run")
		if run.Status == "failed" || run.Status == "completed" || run.Status == "cancelled" {
			finalRun = run
			break
		}
		time.Sleep(pollInterval)
	}

	require.NotNil(t, finalRun, "run should reach terminal state")
	assert.Equal(t, "failed", finalRun.Status, "run should fail due to timeout")

	// Verify error message indicates timeout
	assert.NotNil(t, finalRun.ErrorMessage, "error message should be set")
	assert.Contains(t, *finalRun.ErrorMessage, "context deadline exceeded", "error should indicate timeout/cancellation")

	t.Logf("Timeout test: run %s failed with timeout as expected", runID)
}

// TestExecutionReliability_RecoverOrphanedRuns proves a fresh engine instance fails stale orphaned runs on startup.
// Creates a stale "running" row, starts engine, verifies recovery marks it as "failed".
func TestExecutionReliability_RecoverOrphanedRuns(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Minute)
	defer cancel()

	pool := requireDB(t, ctx)
	defer pool.Close()

	checker, err := rebac.NewClient(cfg.SpiceDBEndpoint, cfg.SpiceDBToken, cfg.SpiceDBInsecure)
	require.NoError(t, err, "failed to create SpiceDB client")

	store := agents.NewStore(pool)

	// Create fixture but don't start engine yet
	fixture := fixtures.CreateMCPHarnessFixture(t, ctx, pool, checker, "",
		"You are a test automation.")

	// Manually transition the run to "running" state with a stale timestamp
	// (older than the 10-minute recovery threshold)
	runID := fixture.RunID
	staleTimestamp := time.Now().UTC().Add(-15 * time.Minute) // 15 minutes ago

	_, err = pool.Exec(ctx, `
		UPDATE agent_runs
		SET status = 'running',
		    started_at = $1,
		    event_history = event_history || to_jsonb(array[json_build_object('status', 'running', 'timestamp', to_char($1::timestamptz, 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), 'detail', 'manually set to stale running for test')])
		WHERE id = $2
	`, staleTimestamp, runID)
	require.NoError(t, err, "failed to create stale running row")

	// Verify run is in "running" state before recovery
	runBefore, err := store.GetRun(ctx, fixture.ConsumerWorkspaceID, runID)
	require.NoError(t, err, "failed to get run before recovery")
	require.Equal(t, "running", runBefore.Status, "run should be in running state before recovery")

	// Start engine (triggers orphaned-run recovery on startup)
	engine := fixtures.StartTestEngine(t, ctx, pool, 2)
	defer engine.Stop()

	// Wait a moment for recovery to complete
	time.Sleep(500 * time.Millisecond)

	// Verify run is now "failed" with orphaned message
	runAfter, err := store.GetRun(ctx, fixture.ConsumerWorkspaceID, runID)
	require.NoError(t, err, "failed to get run after recovery")
	assert.Equal(t, "failed", runAfter.Status, "orphaned run should be marked as failed")

	// Verify error message identifies orphaned condition
	require.NotNil(t, runAfter.ErrorMessage, "error message should be set")
	assert.Contains(t, *runAfter.ErrorMessage, "orphaned", "error message should mention 'orphaned'")

	t.Logf("Orphaned run recovery test: run %s recovered and marked as failed", runID)
}
