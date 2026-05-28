package aigateway

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/telemetry"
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

func TestTelemetryAdapter_NilOutcome(t *testing.T) {
	reg := prometheus.NewRegistry()
	metrics := telemetry.NewMetrics(reg)
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))

	adapter := NewTelemetryAdapter(metrics, logger)

	// Should not panic
	adapter.AnnotateRouting(context.Background(), nil)
	adapter.RecordCompletion(context.Background(), nil)
}
