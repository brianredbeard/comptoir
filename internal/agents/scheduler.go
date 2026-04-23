package agents

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Scheduler polls for due schedules and creates runs
type Scheduler struct {
	store    *Store
	interval time.Duration
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

// NewScheduler creates a new scheduler with the given poll interval
func NewScheduler(store *Store, interval time.Duration) *Scheduler {
	return &Scheduler{
		store:    store,
		interval: interval,
	}
}

// Start launches the background scheduler goroutine
func (s *Scheduler) Start(ctx context.Context) {
	ctx, s.cancel = context.WithCancel(ctx)
	s.wg.Add(1)

	go func() {
		defer s.wg.Done()
		s.run(ctx)
	}()
}

// Stop gracefully shuts down the scheduler
func (s *Scheduler) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	s.wg.Wait()
}

// run is the main scheduler loop
func (s *Scheduler) run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	// Run immediately on start
	s.poll(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.poll(ctx)
		}
	}
}

// poll checks for due schedules and creates runs
func (s *Scheduler) poll(parentCtx context.Context) {
	// Use timeout context for each poll iteration to ensure shutdown isn't blocked
	ctx, cancel := context.WithTimeout(parentCtx, 10*time.Second)
	defer cancel()

	schedules, err := s.store.GetDueSchedules(ctx)
	if err != nil {
		slog.Error("failed to get due schedules", "error", err)
		return
	}

	for _, schedule := range schedules {
		run, err := s.store.ClaimAndCreateRun(ctx, schedule)
		if err != nil {
			slog.Error("failed to claim and create run", "error", err, "schedule_id", schedule.ID)
			continue
		}
		if run == nil {
			// Another instance already claimed this schedule
			continue
		}

		slog.Info("created scheduled run",
			"run_id", run.ID,
			"schedule_id", schedule.ID,
			"workspace_id", schedule.WorkspaceID,
			"install_id", schedule.InstallID)
	}
}
