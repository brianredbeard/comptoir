package aigateway

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/telemetry"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestTelemetryAdapter_RecordCompletion(t *testing.T) {
	reg := prometheus.NewRegistry()
	metrics := telemetry.NewMetrics(reg)

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))

	adapter := NewTelemetryAdapter(metrics, logger)

	outcome := &core.RouteOutcome{
		ProviderName:       "gemini",
		ActualDeploymentID: "deploy-123",
		ResolvedModel:      "models/gemini-2.5-flash",
		FallbackUsed:       false,
		RetryCount:         0,
		Degraded:           false,
		FinalStatus:        "success",
		TotalLatency:       100 * time.Millisecond,
		Attempts:           []core.RouteAttempt{{DeploymentID: "deploy-123", ProviderName: "gemini"}},
	}

	adapter.RecordCompletion(context.Background(), outcome)

	// Verify Prometheus counter incremented
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("failed to gather metrics: %v", err)
	}
	if len(families) == 0 {
		t.Error("expected metrics to be recorded")
	}

	// Verify structured log emitted
	if logBuf.Len() == 0 {
		t.Error("expected log output")
	}
	if !bytes.Contains(logBuf.Bytes(), []byte("gemini")) {
		t.Error("expected log to contain provider name")
	}
}

// Phase 8B Task 9: a single RecordCompletion for a degraded fallback route must
// update metrics (with the fallback label), the structured log (with degraded +
// fallback + skip fields), and the per-attempt span events together.
func TestTelemetryAdapter_RecordCompletion_DegradedFallback_AllSinks(t *testing.T) {
	reg := prometheus.NewRegistry()
	metrics := telemetry.NewMetrics(reg)

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	adapter := NewTelemetryAdapter(metrics, logger)

	// Recording span so AddAttemptEvents has somewhere to write.
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
	ctx, span := tp.Tracer("test").Start(context.Background(), "req")

	outcome := &core.RouteOutcome{
		ProviderName:        "fallback-prov",
		ActualDeploymentID:  "dep-fallback",
		PrimaryDeploymentID: "dep-primary",
		ResolvedModel:       "resolved-model",
		FallbackUsed:        true,
		RetryCount:          1,
		Degraded:            true,
		FinalStatus:         "fallback",
		TotalLatency:        50 * time.Millisecond,
		Attempts: []core.RouteAttempt{
			{DeploymentID: "dep-primary", ProviderName: "primary-prov", Skipped: true, SkipReason: "unhealthy"},
			{DeploymentID: "dep-fallback", ProviderName: "fallback-prov", AttemptNum: 1},
		},
	}

	adapter.RecordCompletion(ctx, outcome)
	span.End()

	// Metrics: the requests counter must be labelled fallback_used="true".
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather metrics: %v", err)
	}
	var sawFallbackLabel bool
	for _, mf := range families {
		for _, m := range mf.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "fallback_used" && l.GetValue() == "true" {
					sawFallbackLabel = true
				}
			}
		}
	}
	if !sawFallbackLabel {
		t.Error("expected a metric labelled fallback_used=true")
	}

	// Log: degraded + fallback fields present.
	logStr := logBuf.String()
	for _, want := range []string{`"degraded":true`, `"fallback_used":true`, `"provider":"fallback-prov"`} {
		if !strings.Contains(logStr, want) {
			t.Errorf("log missing %s; got %s", want, logStr)
		}
	}

	// Attempt events: skip event with reason must be present on the span.
	spans := sr.Ended()
	if len(spans) != 1 {
		t.Fatalf("expected 1 span, got %d", len(spans))
	}
	var sawSkip bool
	for _, e := range spans[0].Events() {
		if e.Name == "aigateway.route.skip" {
			for _, a := range e.Attributes {
				if string(a.Key) == "skip_reason" && a.Value.Emit() == "unhealthy" {
					sawSkip = true
				}
			}
		}
	}
	if !sawSkip {
		t.Error("expected a route.skip span event with skip_reason=unhealthy")
	}
}

func TestTelemetryAdapter_NilOutcome(t *testing.T) {
	reg := prometheus.NewRegistry()
	metrics := telemetry.NewMetrics(reg)
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))

	adapter := NewTelemetryAdapter(metrics, logger)

	// Should not panic
	adapter.AnnotateRouting(context.Background(), nil)
	adapter.RecordCompletion(context.Background(), nil)
}
