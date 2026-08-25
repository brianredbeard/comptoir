package openai

import (
	"net/http/httptest"
	"testing"

	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

func TestSetGatewayHeaders_Normal(t *testing.T) {
	rec := httptest.NewRecorder()
	outcome := &core.RouteOutcome{
		ProviderName:       "gemini",
		ActualDeploymentID: "deploy-uuid-123",
		ResolvedModel:      "models/gemini-2.5-flash",
		RetryCount:         0,
		FallbackUsed:       false,
		Degraded:           false,
	}

	SetGatewayHeaders(rec, outcome, true)

	// 5 always-present headers
	if got := rec.Header().Get("X-Gateway-Version"); got != "1" {
		t.Errorf("expected X-Gateway-Version=1, got %q", got)
	}
	if got := rec.Header().Get("X-Gateway-Provider"); got != "gemini" {
		t.Errorf("expected X-Gateway-Provider=gemini, got %q", got)
	}
	if got := rec.Header().Get("X-Gateway-Deployment"); got != "deploy-uuid-123" {
		t.Errorf("expected X-Gateway-Deployment=deploy-uuid-123, got %q", got)
	}
	if got := rec.Header().Get("X-Gateway-Model"); got != "models/gemini-2.5-flash" {
		t.Errorf("expected X-Gateway-Model=models/gemini-2.5-flash, got %q", got)
	}
	if got := rec.Header().Get("X-Gateway-Retry-Count"); got != "0" {
		t.Errorf("expected X-Gateway-Retry-Count=0, got %q", got)
	}

	// Conditional headers should be absent
	if got := rec.Header().Get("X-Gateway-Fallback"); got != "" {
		t.Errorf("expected X-Gateway-Fallback to be absent, got %q", got)
	}
	if got := rec.Header().Get("X-Gateway-Degraded"); got != "" {
		t.Errorf("expected X-Gateway-Degraded to be absent, got %q", got)
	}
}

func TestSetGatewayHeaders_FallbackDegraded(t *testing.T) {
	rec := httptest.NewRecorder()
	outcome := &core.RouteOutcome{
		ProviderName:       "openai",
		ActualDeploymentID: "deploy-uuid-456",
		ResolvedModel:      "gpt-4o",
		RetryCount:         2,
		FallbackUsed:       true,
		Degraded:           true,
	}

	SetGatewayHeaders(rec, outcome, true)

	// 5 always + 2 conditional = 7 headers
	if got := rec.Header().Get("X-Gateway-Fallback"); got != "true" {
		t.Errorf("expected X-Gateway-Fallback=true, got %q", got)
	}
	if got := rec.Header().Get("X-Gateway-Degraded"); got != "true" {
		t.Errorf("expected X-Gateway-Degraded=true, got %q", got)
	}
	if got := rec.Header().Get("X-Gateway-Retry-Count"); got != "2" {
		t.Errorf("expected X-Gateway-Retry-Count=2, got %q", got)
	}
}

func TestSetGatewayHeaders_NilOutcome(t *testing.T) {
	rec := httptest.NewRecorder()
	SetGatewayHeaders(rec, nil, true)

	// No headers should be set
	if got := rec.Header().Get("X-Gateway-Provider"); got != "" {
		t.Errorf("expected no headers for nil outcome, got Provider=%q", got)
	}
}

func TestSetGatewayHeaders_FeatureFlagDisabled(t *testing.T) {
	rec := httptest.NewRecorder()
	outcome := &core.RouteOutcome{
		ProviderName:       "gemini",
		ActualDeploymentID: "deploy-123",
		ResolvedModel:      "models/gemini-2.5-flash",
	}

	SetGatewayHeaders(rec, outcome, false)

	// No headers should be set when feature flag is disabled
	if got := rec.Header().Get("X-Gateway-Provider"); got != "" {
		t.Errorf("expected no headers when disabled, got Provider=%q", got)
	}
}
