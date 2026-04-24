package agents

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/redhat/chatplatform/pkg/models"
)

// WorkerPool manages a bounded pool of worker goroutines for run execution
type WorkerPool struct {
	executor Executor
	store    *Store
	work     chan *models.AgentRun // buffered to pool size
	wg       sync.WaitGroup
	size     int
}

// NewWorkerPool creates a new worker pool with the specified size
func NewWorkerPool(executor Executor, store *Store, size int) *WorkerPool {
	return &WorkerPool{
		executor: executor,
		store:    store,
		work:     make(chan *models.AgentRun, size),
		size:     size,
	}
}

// Start launches the worker goroutines
func (p *WorkerPool) Start() {
	for i := 0; i < p.size; i++ {
		p.wg.Add(1)
		go p.worker(i)
	}
}

// worker processes runs from the work channel
func (p *WorkerPool) worker(id int) {
	defer p.wg.Done()

	for run := range p.work {
		func() {
			// Recover from panics
			defer func() {
				if r := recover(); r != nil {
					slog.Error("worker panic recovered", "worker_id", id, "run_id", run.ID, "panic", r)
					// Use timeout context for panic recovery (not indefinite Background)
					recoveryCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					p.store.FailRun(recoveryCtx, run.WorkspaceID, run.ID, "worker panic")
				}
			}()

			// Load execution context
			execCtx, err := p.store.LoadExecutionContext(context.Background(), run)
			if err != nil {
				slog.Error("load execution context failed", "run_id", run.ID, "error", err)
				p.store.FailRun(context.Background(), run.WorkspaceID, run.ID, "failed to load execution context: "+err.Error())
				return
			}

			// Execute
			if err := p.executor.Execute(context.Background(), run, execCtx); err != nil {
				slog.Error("run execution failed", "run_id", run.ID, "error", err)
				// Executor already called FailRun if appropriate
			}
		}()
	}
}

// Available returns how many runs the pool can currently accept
func (p *WorkerPool) Available() int {
	return cap(p.work) - len(p.work)
}

// Dispatch sends a run to the worker pool
// Panics if the channel is full — caller must check Available() first
func (p *WorkerPool) Dispatch(run *models.AgentRun) {
	select {
	case p.work <- run:
		// Dispatched successfully
	default:
		panic("worker pool channel full — caller must check Available() before Dispatch")
	}
}

// Stop gracefully shuts down the worker pool
func (p *WorkerPool) Stop() {
	close(p.work)
	p.wg.Wait()
}
