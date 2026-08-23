package agents

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/admin"
	"github.com/redhat/chatplatform/internal/audit"
	mcpPkg "github.com/redhat/chatplatform/internal/mcp"
	"github.com/redhat/chatplatform/internal/mcpctrl"
	"github.com/redhat/chatplatform/internal/platform/llm"
	"github.com/redhat/chatplatform/internal/rebac"
	gwruntime "github.com/redhat/chatplatform/pkg/aigateway/runtime"
	"github.com/redhat/chatplatform/pkg/models"
)

// EngineConfig holds configuration for the engine
type EngineConfig struct {
	Store            *Store
	MCPStore         *mcpctrl.Store
	ProviderRegistry *llm.ProviderRegistry
	SessionFactory   *mcpPkg.SessionFactory
	ModelStore       *admin.ModelStore
	Checker          rebac.Checker
	AuditLogger      *audit.Logger      // optional, nil = no audit trail
	GatewayRuntime   *gwruntime.Runtime // optional; routes user-initiated runs through the governed gateway
	MaxWorkers       int                // default: 5
	PollInterval     time.Duration      // default: 10s
	ClaimBatchSize   int                // default: 5
}

// CancelNotifier notifies the engine of run cancellations
type CancelNotifier interface {
	CancelRun(runID uuid.UUID)
}

// Engine orchestrates run execution via a worker pool
type Engine struct {
	store          *Store
	pool           *WorkerPool
	pollInterval   time.Duration
	claimBatchSize int
	wakeup         chan struct{}
	cancel         context.CancelFunc
	wg             sync.WaitGroup
	// Cancellation support
	runContexts    map[uuid.UUID]context.CancelFunc
	runContextsMux sync.Mutex
}

// NewEngine creates a new execution engine
func NewEngine(cfg EngineConfig) *Engine {
	// Validate required dependencies
	if cfg.Checker == nil {
		panic("EngineConfig.Checker is required for workspace-scoped authorization - cannot be nil")
	}

	// Set defaults
	if cfg.MaxWorkers == 0 {
		cfg.MaxWorkers = 5
	}
	if cfg.PollInterval == 0 {
		cfg.PollInterval = 10 * time.Second
	}
	if cfg.ClaimBatchSize == 0 {
		cfg.ClaimBatchSize = 5
	}

	// Create executor
	executor := NewLLMExecutor(
		cfg.MCPStore,
		cfg.SessionFactory,
		cfg.ProviderRegistry,
		cfg.Store,
		cfg.ModelStore,
		cfg.Checker,
		cfg.AuditLogger,
		cfg.GatewayRuntime,
	)

	engine := &Engine{
		store:          cfg.Store,
		pollInterval:   cfg.PollInterval,
		claimBatchSize: cfg.ClaimBatchSize,
		wakeup:         make(chan struct{}, 1), // Buffered for coalescing
		runContexts:    make(map[uuid.UUID]context.CancelFunc),
	}

	// Wrap executor with cancellation support
	wrappedExecutor := &executorWithCancellation{
		inner:  executor,
		engine: engine,
	}

	// Create worker pool with wrapped executor
	pool := NewWorkerPool(wrappedExecutor, cfg.Store, cfg.MaxWorkers)
	engine.pool = pool

	return engine
}

// NewEngineWithExecutor creates an engine with a custom executor (for testing)
func NewEngineWithExecutor(cfg EngineConfig, executor Executor) *Engine {
	// Set defaults
	if cfg.MaxWorkers == 0 {
		cfg.MaxWorkers = 5
	}
	if cfg.PollInterval == 0 {
		cfg.PollInterval = 10 * time.Second
	}
	if cfg.ClaimBatchSize == 0 {
		cfg.ClaimBatchSize = 5
	}

	engine := &Engine{
		store:          cfg.Store,
		pollInterval:   cfg.PollInterval,
		claimBatchSize: cfg.ClaimBatchSize,
		wakeup:         make(chan struct{}, 1),
		runContexts:    make(map[uuid.UUID]context.CancelFunc),
	}

	// Wrap executor with cancellation support
	wrappedExecutor := &executorWithCancellation{
		inner:  executor,
		engine: engine,
	}

	// Create worker pool with wrapped executor
	pool := NewWorkerPool(wrappedExecutor, cfg.Store, cfg.MaxWorkers)
	engine.pool = pool

	return engine
}

// Start launches the engine
func (e *Engine) Start(ctx context.Context) {
	ctx, e.cancel = context.WithCancel(ctx)
	e.wg.Add(1)

	// Recover orphaned runs from previous server instance
	if count, err := e.recoverOrphanedRuns(ctx); err != nil {
		slog.Error("orphaned run recovery failed", "error", err)
	} else if count > 0 {
		slog.Info("recovered orphaned runs", "count", count)
	}

	// Start worker pool
	e.pool.Start()

	// Start polling goroutine
	go func() {
		defer e.wg.Done()
		e.pollLoop(ctx)
	}()

	slog.Info("agent execution engine started",
		"workers", e.pool.size,
		"poll_interval", e.pollInterval)
}

// pollLoop polls for pending runs and dispatches to workers
func (e *Engine) pollLoop(ctx context.Context) {
	ticker := time.NewTicker(e.pollInterval)
	defer ticker.Stop()

	// Run immediately on start
	e.claimAndDispatch(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			e.claimAndDispatch(ctx)
		case <-e.wakeup:
			// Immediate claim triggered by SubmitRun
			e.claimAndDispatch(ctx)
		}
	}
}

// claimAndDispatch claims available runs and dispatches to workers
func (e *Engine) claimAndDispatch(ctx context.Context) {
	// Check worker capacity
	available := e.pool.Available()
	if available == 0 {
		return // All workers busy
	}

	// Claim only as many as we have capacity for
	limit := available
	if limit > e.claimBatchSize {
		limit = e.claimBatchSize
	}

	runs, err := e.store.ClaimPendingRuns(ctx, limit)
	if err != nil {
		slog.Error("claim pending runs failed", "error", err)
		return
	}

	if len(runs) == 0 {
		return
	}

	slog.Info("claimed runs for execution", "count", len(runs))

	// Dispatch to workers
	for _, run := range runs {
		e.pool.Dispatch(run)
	}
}

// SubmitRun triggers an immediate claim cycle (for interface invocation)
func (e *Engine) SubmitRun(runID uuid.UUID) {
	// Non-blocking send to wake-up channel (coalescing notifications)
	select {
	case e.wakeup <- struct{}{}:
		// Signal sent
	default:
		// Channel already has a pending wake-up
	}
}

// CancelRun cancels the execution context for a running run
func (e *Engine) CancelRun(runID uuid.UUID) {
	e.runContextsMux.Lock()
	defer e.runContextsMux.Unlock()

	if cancelFunc, exists := e.runContexts[runID]; exists {
		cancelFunc()
		slog.Info("run context cancelled", "run_id", runID)
	}
}

// registerRunContext stores the cancel function for a run
func (e *Engine) registerRunContext(runID uuid.UUID, cancelFunc context.CancelFunc) {
	e.runContextsMux.Lock()
	defer e.runContextsMux.Unlock()
	e.runContexts[runID] = cancelFunc
}

// unregisterRunContext removes the cancel function for a run
func (e *Engine) unregisterRunContext(runID uuid.UUID) {
	e.runContextsMux.Lock()
	defer e.runContextsMux.Unlock()
	delete(e.runContexts, runID)
}

// recoverOrphanedRuns fails runs that were left in running state from a previous server instance
func (e *Engine) recoverOrphanedRuns(ctx context.Context) (int, error) {
	// Orphaned = running for more than 10 minutes (2× default timeout)
	return e.store.FailOrphanedRuns(ctx, 10*time.Minute)
}

// executorWithCancellation wraps an executor to add per-run context management
type executorWithCancellation struct {
	inner  Executor
	engine *Engine
}

func (e *executorWithCancellation) Execute(ctx context.Context, run *models.AgentRun, execCtx *ExecutionContext) error {
	// Create cancellable context with 5-minute timeout
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	// Register cancel func
	e.engine.registerRunContext(run.ID, cancel)
	defer e.engine.unregisterRunContext(run.ID)

	// Execute with cancellable context
	return e.inner.Execute(runCtx, run, execCtx)
}

// Stop gracefully shuts down the engine
func (e *Engine) Stop() {
	if e.cancel != nil {
		e.cancel()
	}
	e.wg.Wait()
	e.pool.Stop()
	slog.Info("agent execution engine stopped")
}
