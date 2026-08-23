package aigateway

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/policy"
)

type fakeGuardrailReader struct {
	rules []*GuardrailRule
	err   error
	calls int
}

func (f *fakeGuardrailReader) ListEnabled(_ context.Context, _ uuid.UUID) ([]*GuardrailRule, error) {
	f.calls++
	return f.rules, f.err
}

func rawJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	return b
}

func reqFor(ws *uuid.UUID, messages []string, maxTokens *int) *policy.Request {
	return &policy.Request{
		// A NORMAL user principal — guardrails must apply to everyone in the
		// workspace, not only workspace admins.
		Principal:    core.Principal{ID: uuid.New(), SubjectType: core.SubjectTypeUser},
		WorkspaceID:  ws,
		UserMessages: messages,
		MaxTokens:    maxTokens,
	}
}

func TestGuardrailStage_BlocksMatchingContentFilterForNormalUser(t *testing.T) {
	ws := uuid.New()
	reader := &fakeGuardrailReader{rules: []*GuardrailRule{{
		ID:       uuid.New(),
		Name:     "no-secrets",
		RuleType: "content_filter",
		Action:   "block",
		Config:   rawJSON(t, map[string][]string{"patterns": {"(?i)secret"}}),
	}}}
	stage := NewGuardrailStage(reader)

	err := stage.Evaluate(context.Background(), reqFor(&ws, []string{"here is a SECRET"}, nil))
	if !errors.Is(err, core.ErrGuardrailViolation) {
		t.Fatalf("expected guardrail violation, got %v", err)
	}
}

func TestGuardrailStage_AllowsNonMatchingContent(t *testing.T) {
	ws := uuid.New()
	reader := &fakeGuardrailReader{rules: []*GuardrailRule{{
		ID: uuid.New(), Name: "no-secrets", RuleType: "content_filter", Action: "block",
		Config: rawJSON(t, map[string][]string{"patterns": {"(?i)secret"}}),
	}}}
	stage := NewGuardrailStage(reader)

	if err := stage.Evaluate(context.Background(), reqFor(&ws, []string{"hello world"}, nil)); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestGuardrailStage_WarnActionDoesNotBlock(t *testing.T) {
	ws := uuid.New()
	reader := &fakeGuardrailReader{rules: []*GuardrailRule{{
		ID: uuid.New(), Name: "warn-secrets", RuleType: "content_filter", Action: "warn",
		Config: rawJSON(t, map[string][]string{"patterns": {"(?i)secret"}}),
	}}}
	stage := NewGuardrailStage(reader)

	if err := stage.Evaluate(context.Background(), reqFor(&ws, []string{"this is secret"}, nil)); err != nil {
		t.Fatalf("warn action must not block, got %v", err)
	}
}

func TestGuardrailStage_TokenLimitBlocks(t *testing.T) {
	ws := uuid.New()
	limit := 100
	reader := &fakeGuardrailReader{rules: []*GuardrailRule{{
		ID: uuid.New(), Name: "cap-tokens", RuleType: "token_limit", Action: "block",
		Config: rawJSON(t, map[string]int{"max_output_tokens": limit}),
	}}}
	stage := NewGuardrailStage(reader)

	over := 200
	if err := stage.Evaluate(context.Background(), reqFor(&ws, nil, &over)); !errors.Is(err, core.ErrGuardrailViolation) {
		t.Fatalf("expected token limit violation, got %v", err)
	}
}

func TestGuardrailStage_NilWorkspaceSkips(t *testing.T) {
	reader := &fakeGuardrailReader{rules: []*GuardrailRule{{
		ID: uuid.New(), Name: "no-secrets", RuleType: "content_filter", Action: "block",
		Config: rawJSON(t, map[string][]string{"patterns": {"(?i)secret"}}),
	}}}
	stage := NewGuardrailStage(reader)

	if err := stage.Evaluate(context.Background(), reqFor(nil, []string{"secret"}, nil)); err != nil {
		t.Fatalf("nil workspace must skip guardrails, got %v", err)
	}
}

func TestGuardrailStage_FailsClosedOnLoadError(t *testing.T) {
	ws := uuid.New()
	reader := &fakeGuardrailReader{err: errors.New("db down")}
	stage := NewGuardrailStage(reader)

	err := stage.Evaluate(context.Background(), reqFor(&ws, []string{"anything"}, nil))
	if err == nil {
		t.Fatal("expected fail-closed error when guardrails cannot be loaded, got nil")
	}
	// A load failure is a service error, not a content violation.
	if errors.Is(err, core.ErrGuardrailViolation) {
		t.Fatalf("load error must not be reported as a guardrail violation: %v", err)
	}
}
