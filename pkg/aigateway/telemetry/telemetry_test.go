package telemetry

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestNewMetrics_Registers(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)

	if m == nil {
		t.Fatal("expected non-nil Metrics")
	}

	// Verify metrics are registered by observing an outcome and checking Gather()
	outcome := &core.RouteOutcome{
		ProviderName: "test",
		FallbackUsed: false,
		FinalStatus:  "success",
		TotalLatency: 100,
	}
	m.ObserveOutcome(outcome)

	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("failed to gather metrics: %v", err)
	}

	names := make(map[string]bool)
	for _, f := range families {
		names[f.GetName()] = true
	}

	expectedMetrics := []string{
		"aigateway_requests_total",
		"aigateway_routing_duration_seconds",
		"aigateway_request_duration_seconds",
	}

	for _, name := range expectedMetrics {
		if !names[name] {
			t.Errorf("expected metric %s to be registered", name)
		}
	}
}

func TestMetrics_ObserveOutcome(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)

	outcome := &core.RouteOutcome{
		ProviderName: "gemini",
		FallbackUsed: false,
		FinalStatus:  "success",
		TotalLatency: 100 * time.Millisecond,
	}

	m.ObserveOutcome(outcome)

	// Gather and verify counters/histograms were incremented/observed
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("failed to gather: %v", err)
	}

	// Should have at least aigateway_requests_total
	found := false
	for _, f := range families {
		if f.GetName() == "aigateway_requests_total" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected requests_total counter to have data")
	}
}

func TestMetrics_ObserveOutcome_NilSafe(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)

	m.ObserveOutcome(nil) // should not panic
}

func TestAnnotateSpan_SetsAttributes(t *testing.T) {
	// Use in-memory span recorder
	sr := tracetest.NewSpanRecorder()
	tp := trace.NewTracerProvider(trace.WithSpanProcessor(sr))
	tracer := tp.Tracer("test")

	ctx, span := tracer.Start(context.Background(), "test")
	outcome := &core.RouteOutcome{
		ProviderName:       "gemini",
		ActualDeploymentID: "deploy-123",
		ResolvedModel:      "models/gemini-2.5-flash",
		RetryCount:         2,
		FallbackUsed:       true,
		Degraded:           false,
		FinalStatus:        "fallback",
	}

	AnnotateSpan(ctx, outcome)
	span.End()

	// Verify span has attributes
	spans := sr.Ended()
	if len(spans) == 0 {
		t.Fatal("expected at least 1 span")
	}

	attrs := spans[0].Attributes()
	// Basic check: verify attributes were set
	if len(attrs) == 0 {
		t.Error("expected span attributes to be set")
	}
}

func TestAnnotateSpan_NilSafe(t *testing.T) {
	AnnotateSpan(context.Background(), nil) // should not panic
}

func TestLogRouteOutcome_ProducesStructuredLog(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	outcome := &core.RouteOutcome{
		ProviderName:        "gemini",
		ActualDeploymentID:  "deploy-123",
		PrimaryDeploymentID: "deploy-123",
		ResolvedModel:       "models/gemini-2.5-flash",
		RetryCount:          0,
		FallbackUsed:        false,
		Degraded:            false,
		FinalStatus:         "success",
		TotalLatency:        150 * time.Millisecond,
		Attempts:            []core.RouteAttempt{{DeploymentID: "deploy-123"}},
	}

	LogRouteOutcome(logger, outcome)

	// Verify log was written
	if buf.Len() == 0 {
		t.Error("expected log output")
	}

	// Should contain JSON with routing fields
	logStr := buf.String()
	if !bytes.Contains(buf.Bytes(), []byte("gemini")) {
		t.Errorf("expected log to contain provider name, got: %s", logStr)
	}
}

func TestLogRouteOutcome_NilSafe(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	LogRouteOutcome(logger, nil) // should not panic
}
