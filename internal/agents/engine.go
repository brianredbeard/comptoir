package agents

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/admin"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/mcpctrl"
	mcpPkg "github.com/redhat/chatplatform/internal/mcp"
	"github.com/redhat/chatplatform/internal/platform/llm"
	"github.com/redhat/chatplatform/internal/rebac"
)

// EngineConfig holds configuration for the engine
type EngineConfig struct {
	Store            *Store
	MCPStore         *mcpctrl.Store
	ProviderRegistry *llm.ProviderRegistry
	SessionFactory   *mcpPkg.SessionFactory
	ModelStore       *admin.ModelStore
	Checker          rebac.Checker
	AuditLogger      *audit.Logger // optional, nil = no audit trail
	MaxWorkers       int            // default: 5
	PollInterval     time.Duration  // default: 10s
	ClaimBatchSize   int            // default: 5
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
}

// NewEngine creates a new execution engine
func NewEngine(cfg EngineConfig) *Engine {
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
	)

	// Create worker pool
	pool := NewWorkerPool(executor, cfg.Store, cfg.MaxWorkers)

	return &Engine{
		store:          cfg.Store,
		pool:           pool,
		pollInterval:   cfg.PollInterval,
		claimBatchSize: cfg.ClaimBatchSize,
		wakeup:         make(chan struct{}, 1), // Buffered for coalescing
	}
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

	// Create worker pool with provided executor
	pool := NewWorkerPool(executor, cfg.Store, cfg.MaxWorkers)

	return &Engine{
		store:          cfg.Store,
		pool:           pool,
		pollInterval:   cfg.PollInterval,
		claimBatchSize: cfg.ClaimBatchSize,
		wakeup:         make(chan struct{}, 1),
	}
}

// Start launches the engine
func (e *Engine) Start(ctx context.Context) {
	ctx, e.cancel = context.WithCancel(ctx)
	e.wg.Add(1)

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

// Stop gracefully shuts down the engine
func (e *Engine) Stop() {
	if e.cancel != nil {
		e.cancel()
	}
	e.wg.Wait()
	e.pool.Stop()
	slog.Info("agent execution engine stopped")
}
