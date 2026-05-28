package aigateway

import (
	"context"
	"log/slog"

	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/telemetry"
)

// TelemetryAdapter implements runtime.TelemetryRecorder by composing telemetry package functions (Phase 8B).
type TelemetryAdapter struct {
	metrics *telemetry.Metrics
	logger  *slog.Logger
}

// NewTelemetryAdapter creates a telemetry adapter.
func NewTelemetryAdapter(metrics *telemetry.Metrics, logger *slog.Logger) *TelemetryAdapter {
	return &TelemetryAdapter{
		metrics: metrics,
		logger:  logger,
	}
}

// AnnotateRouting sets OTel span attributes (routing-time).
func (a *TelemetryAdapter) AnnotateRouting(ctx context.Context, outcome *core.RouteOutcome) {
	telemetry.AnnotateSpan(ctx, outcome)
}

// RecordCompletion emits metrics, logs, and per-attempt OTel events (completion-time).
func (a *TelemetryAdapter) RecordCompletion(ctx context.Context, outcome *core.RouteOutcome) {
	a.metrics.ObserveOutcome(outcome)
	telemetry.AddAttemptEvents(ctx, outcome)
	telemetry.LogRouteOutcome(a.logger, outcome)
}
