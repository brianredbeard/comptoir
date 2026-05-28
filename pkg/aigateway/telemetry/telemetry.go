package telemetry

import (
	"context"
	"log/slog"
	"strconv"

	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// Metrics holds Prometheus metrics for gateway routing (Phase 8B).
type Metrics struct {
	RequestsTotal      *prometheus.CounterVec   // by provider, fallback_used, status
	RoutingDuration    *prometheus.HistogramVec // by provider
	RequestDuration    *prometheus.HistogramVec // by provider, status
}

// NewMetrics creates and registers gateway routing metrics.
// Use prometheus.DefaultRegisterer in production, prometheus.NewRegistry() in tests.
func NewMetrics(reg prometheus.Registerer) *Metrics {
	m := &Metrics{
		RequestsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "aigateway",
				Name:      "requests_total",
				Help:      "Total gateway requests by provider and outcome.",
			},
			[]string{"provider", "fallback_used", "status"},
		),
		RoutingDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: "aigateway",
				Name:      "routing_duration_seconds",
				Help:      "Time to make routing decision.",
				Buckets:   prometheus.DefBuckets,
			},
			[]string{"provider"},
		),
		RequestDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: "aigateway",
				Name:      "request_duration_seconds",
				Help:      "Total request duration including routing and execution.",
				Buckets:   prometheus.DefBuckets,
			},
			[]string{"provider", "status"},
		),
	}

	reg.MustRegister(m.RequestsTotal, m.RoutingDuration, m.RequestDuration)
	return m
}

// ObserveOutcome records Prometheus metrics from a RouteOutcome.
// Nil-safe.
func (m *Metrics) ObserveOutcome(outcome *core.RouteOutcome) {
	if outcome == nil {
		return
	}

	m.RequestsTotal.WithLabelValues(
		outcome.ProviderName,
		strconv.FormatBool(outcome.FallbackUsed),
		outcome.FinalStatus,
	).Inc()

	m.RoutingDuration.WithLabelValues(outcome.ProviderName).
		Observe(outcome.TotalLatency.Seconds())

	m.RequestDuration.WithLabelValues(outcome.ProviderName, outcome.FinalStatus).
		Observe(outcome.TotalLatency.Seconds())
}

// AnnotateSpan adds routing decision attributes to the current OTel span.
// Called at routing time (Phase 8B). Nil-safe.
func AnnotateSpan(ctx context.Context, outcome *core.RouteOutcome) {
	span := trace.SpanFromContext(ctx)
	if !span.IsRecording() || outcome == nil {
		return
	}

	span.SetAttributes(
		attribute.String("aigateway.route.provider", outcome.ProviderName),
		attribute.String("aigateway.route.deployment", outcome.ActualDeploymentID),
		attribute.String("aigateway.route.model", outcome.ResolvedModel),
		attribute.Int("aigateway.route.retry_count", outcome.RetryCount),
		attribute.Bool("aigateway.route.fallback_used", outcome.FallbackUsed),
		attribute.Bool("aigateway.route.degraded", outcome.Degraded),
		attribute.String("aigateway.route.status", outcome.FinalStatus),
	)
}

// AddAttemptEvents adds per-attempt span events to the current OTel span.
// Called at completion time (Phase 8B). Nil-safe.
func AddAttemptEvents(ctx context.Context, outcome *core.RouteOutcome) {
	span := trace.SpanFromContext(ctx)
	if !span.IsRecording() || outcome == nil {
		return
	}

	for _, attempt := range outcome.Attempts {
		attrs := []attribute.KeyValue{
			attribute.String("deployment", attempt.DeploymentID),
			attribute.String("provider", attempt.ProviderName),
			attribute.Int("attempt_num", attempt.AttemptNum),
			attribute.String("error_class", attempt.ErrorClass),
		}

		if attempt.Skipped {
			attrs = append(attrs, attribute.String("skip_reason", attempt.SkipReason))
			span.AddEvent("aigateway.route.skip", trace.WithAttributes(attrs...))
		} else if attempt.ErrorClass != "" {
			attrs = append(attrs, attribute.String("error_message", attempt.ErrorMessage))
			span.AddEvent("aigateway.route.failure", trace.WithAttributes(attrs...))
		} else {
			span.AddEvent("aigateway.route.success", trace.WithAttributes(attrs...))
		}
	}
}

// LogRouteOutcome emits a structured log entry for a gateway route execution.
// Called at completion time (Phase 8B). Nil-safe.
func LogRouteOutcome(logger *slog.Logger, outcome *core.RouteOutcome) {
	if outcome == nil {
		return
	}

	logger.Info("gateway.route.outcome",
		"provider", outcome.ProviderName,
		"deployment", outcome.ActualDeploymentID,
		"model", outcome.ResolvedModel,
		"primary_deployment", outcome.PrimaryDeploymentID,
		"fallback_used", outcome.FallbackUsed,
		"retry_count", outcome.RetryCount,
		"degraded", outcome.Degraded,
		"status", outcome.FinalStatus,
		"total_latency_ms", outcome.TotalLatency.Milliseconds(),
		"attempts", len(outcome.Attempts),
	)
}
