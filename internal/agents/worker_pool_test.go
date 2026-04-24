package agents

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockExecutor for testing
type mockExecutor struct {
	mu        sync.Mutex
	execCalls []uuid.UUID
	execErr   error
	execDelay time.Duration
}

func (m *mockExecutor) Execute(ctx context.Context, run *models.AgentRun, execCtx *ExecutionContext) error {
	m.mu.Lock()
	m.execCalls = append(m.execCalls, run.ID)
	delay := m.execDelay
	err := m.execErr
	m.mu.Unlock()

	if delay > 0 {
		time.Sleep(delay)
	}
	return err
}

func (m *mockExecutor) getExecCalls() []uuid.UUID {
	m.mu.Lock()
	defer m.mu.Unlock()
	calls := make([]uuid.UUID, len(m.execCalls))
	copy(calls, m.execCalls)
	return calls
}

func TestWorkerPool_Available(t *testing.T) {
	executor := &mockExecutor{}
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	pool := NewWorkerPool(executor, store, 5)

	assert.Equal(t, 5, pool.Available(), "Should report full capacity initially")

	// Dispatch one run
	run := &models.AgentRun{ID: uuid.New()}
	pool.Dispatch(run)

	assert.Equal(t, 4, pool.Available(), "Should report reduced capacity after dispatch")
}

func TestWorkerPool_DispatchExecution(t *testing.T) {
	executor := &mockExecutor{}
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	wsID := uuid.New()
	installID := uuid.New()
	blueprintID := uuid.New()
	versionID := uuid.New()
	now := time.Now()
	manifestBytes := []byte(`{"instructions":"Test"}`)

	store := &Store{pool: mock}

	// Expect LoadExecutionContext query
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

	pool := NewWorkerPool(executor, store, 2)
	pool.Start()
	defer pool.Stop()

	run := &models.AgentRun{ID: uuid.New(), WorkspaceID: wsID, InstallID: &installID}
	pool.Dispatch(run)

	// Wait for execution
	time.Sleep(100 * time.Millisecond)

	calls := executor.getExecCalls()
	assert.Len(t, calls, 1)
	assert.Equal(t, run.ID, calls[0])
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestWorkerPool_StartStopDrain(t *testing.T) {
	var execCount atomic.Int32
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	wsID := uuid.New()
	installID := uuid.New()
	blueprintID := uuid.New()
	versionID := uuid.New()
	now := time.Now()
	manifestBytes := []byte(`{"instructions":"Test"}`)

	store := &Store{pool: mock}

	// Expect LoadExecutionContext for each run
	for i := 0; i < 2; i++ {
		mock.ExpectQuery("SELECT (.+) FROM agent_installs").
			WithArgs(pgxmock.AnyArg(), wsID).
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
	}

	// Use custom executor to count calls
	customExec := &customMockExecutor{
		execFunc: func(ctx context.Context, run *models.AgentRun, execCtx *ExecutionContext) error {
			execCount.Add(1)
			time.Sleep(50 * time.Millisecond)
			return nil
		},
	}

	pool := NewWorkerPool(customExec, store, 2)
	pool.Start()

	// Dispatch 2 runs
	pool.Dispatch(&models.AgentRun{ID: uuid.New(), WorkspaceID: wsID, InstallID: &installID})
	pool.Dispatch(&models.AgentRun{ID: uuid.New(), WorkspaceID: wsID, InstallID: &installID})

	// Stop should wait for all to complete (drain)
	pool.Stop()

	// Both should have executed
	assert.Equal(t, int32(2), execCount.Load())
}

// customMockExecutor allows injecting a custom exec function
type customMockExecutor struct {
	execFunc func(context.Context, *models.AgentRun, *ExecutionContext) error
}

func (m *customMockExecutor) Execute(ctx context.Context, run *models.AgentRun, execCtx *ExecutionContext) error {
	if m.execFunc != nil {
		return m.execFunc(ctx, run, execCtx)
	}
	return nil
}
