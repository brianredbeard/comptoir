package agents

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockCheckerEngine for testing
type mockCheckerEngine struct{}

func (m *mockCheckerEngine) Check(ctx context.Context, req rebac.CheckRequest) (bool, error) {
	return true, nil
}
func (m *mockCheckerEngine) LookupResources(ctx context.Context, req rebac.LookupRequest) (*rebac.LookupResult, error) {
	return nil, nil
}
func (m *mockCheckerEngine) LookupSubjects(ctx context.Context, req rebac.LookupRequest) ([]string, error) {
	return nil, nil
}
func (m *mockCheckerEngine) WriteRelationships(ctx context.Context, updates []rebac.RelationshipUpdate) error {
	return nil
}
func (m *mockCheckerEngine) ReadRelationships(ctx context.Context, req rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

func (m *mockCheckerEngine) CheckBulk(_ context.Context, _ []rebac.CheckRequest) ([]bool, error) {
	return nil, nil
}

func TestEngine_StartStop(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	// Expect orphaned run recovery on startup
	mock.ExpectExec("UPDATE agent_runs SET status = 'failed'").
		WithArgs(pgxmock.AnyArg()).                      // olderThan duration
		WillReturnResult(pgxmock.NewResult("UPDATE", 0)) // No orphaned runs

	// Expect polling cycles: startup immediate + one ticker poll at 100ms
	mock.ExpectQuery("WITH claimed AS").
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"id"}))
	mock.ExpectQuery("WITH claimed AS").
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"id"}))

	cfg := EngineConfig{
		Store:          store,
		Checker:        &mockCheckerEngine{},
		MaxWorkers:     2,
		PollInterval:   100 * time.Millisecond,
		ClaimBatchSize: 5,
	}

	engine := NewEngine(cfg)
	engine.Start(context.Background())

	time.Sleep(150 * time.Millisecond) // Let one poll happen
	engine.Stop()

	// Should start and stop cleanly
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestEngine_PollingClaimsRuns(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	wsID := uuid.New()
	runID := uuid.New()
	installID := uuid.New()
	now := time.Now()

	store := &Store{pool: mock}

	// Expect orphaned run recovery on startup
	mock.ExpectExec("UPDATE agent_runs SET status = 'failed'").
		WithArgs(pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))

	// First poll: claim 1 run
	mock.ExpectQuery("WITH claimed AS").
		WithArgs(2). // min(claimBatchSize=5, available=2)
		WillReturnRows(pgxmock.NewRows([]string{"id", "workspace_id", "install_id", "status", "trigger_type", "trigger_ref", "initiated_by", "started_at", "completed_at", "error_message", "artifacts", "event_history", "billing_workspace_id", "created_at"}).
			AddRow(runID, wsID, &installID, "running", "manual", nil, nil, &now, nil, nil, nil, json.RawMessage(`[{"status":"running","timestamp":"2026-04-24T00:00:00Z"}]`), wsID, now))

	// LoadExecutionContext will be called
	blueprintID := uuid.New()
	versionID := uuid.New()
	manifestBytes := []byte(`{"instructions":"Test"}`)

	mock.ExpectQuery("SELECT (.+) FROM agent_installs").
		WithArgs(installID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{
			"ai_id", "ai_workspace_id", "ai_blueprint_id", "ai_blueprint_version_id",
			"ai_display_name", "ai_status", "ai_update_channel", "ai_overrides",
			"ai_created_by", "ai_created_at", "ai_updated_at",
			"v_id", "v_blueprint_id", "v_version", "v_manifest",
			"v_published_at", "v_created_by", "v_created_at",
		}).AddRow(
			installID, wsID, &blueprintID, &versionID,
			"Test", "active", "pinned", []byte(`{}`),
			nil, now, now,
			versionID, blueprintID, "1.0.0", manifestBytes,
			now, nil, now,
		))

	// Subsequent polls: no more runs (test runs for 250ms with 100ms interval = ~2 more polls)
	mock.ExpectQuery("WITH claimed AS").
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"id"}))
	mock.ExpectQuery("WITH claimed AS").
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"id"}))

	cfg := EngineConfig{
		Store:          store,
		Checker:        &mockCheckerEngine{},
		MaxWorkers:     2,
		PollInterval:   100 * time.Millisecond,
		ClaimBatchSize: 5,
	}

	// Use a spy executor to verify execution
	var execCount atomic.Int32
	executor := &customMockExecutor{
		execFunc: func(ctx context.Context, run *models.AgentRun, execCtx *ExecutionContext) error {
			execCount.Add(1)
			return nil
		},
	}

	engine := NewEngineWithExecutor(cfg, executor)
	engine.Start(context.Background())

	time.Sleep(250 * time.Millisecond) // Let polls happen
	engine.Stop()

	// Should have executed the claimed run
	assert.Equal(t, int32(1), execCount.Load())
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestEngine_SubmitRunWakeup(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	// Expect orphaned run recovery on startup
	mock.ExpectExec("UPDATE agent_runs SET status = 'failed'").
		WithArgs(pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))

	// Expect polling cycles: startup immediate + SubmitRun wake-up (no ticker poll before Stop)
	mock.ExpectQuery("WITH claimed AS").
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"id"}))
	mock.ExpectQuery("WITH claimed AS").
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"id"}))

	cfg := EngineConfig{
		Store:          store,
		Checker:        &mockCheckerEngine{},
		MaxWorkers:     2,
		PollInterval:   1 * time.Second, // Long interval
		ClaimBatchSize: 5,
	}

	engine := NewEngine(cfg)
	engine.Start(context.Background())

	time.Sleep(50 * time.Millisecond) // Wait for startup

	// Trigger immediate claim via SubmitRun
	engine.SubmitRun(uuid.New())

	time.Sleep(150 * time.Millisecond) // Should trigger claim before poll interval
	engine.Stop()

	// Should have made at least one claim attempt (from SubmitRun wake-up)
	require.NoError(t, mock.ExpectationsWereMet())
}
