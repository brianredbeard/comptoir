package aigateway

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/usage"
)

type fakeGuardrailLister struct {
	rows []*usage.Guardrail
	err  error
}

func (f *fakeGuardrailLister) ListEnabled(_ context.Context, _ uuid.UUID) ([]*usage.Guardrail, error) {
	return f.rows, f.err
}

func TestGuardrailStoreAdapter_MapsRows(t *testing.T) {
	id := uuid.New()
	lister := &fakeGuardrailLister{rows: []*usage.Guardrail{{
		ID:       id,
		Name:     "no-secrets",
		RuleType: "content_filter",
		Config:   json.RawMessage(`{"patterns":["x"]}`),
		Action:   "block",
		Priority: 7,
	}}}
	adapter := NewGuardrailStoreAdapter(lister)

	rules, err := adapter.ListEnabled(context.Background(), uuid.New())
	if err != nil {
		t.Fatalf("ListEnabled: %v", err)
	}
	if len(rules) != 1 {
		t.Fatalf("expected 1 rule, got %d", len(rules))
	}
	r := rules[0]
	if r.ID != id || r.Name != "no-secrets" || r.RuleType != "content_filter" || r.Action != "block" || r.Priority != 7 {
		t.Fatalf("mapping mismatch: %+v", r)
	}
	if string(r.Config) != `{"patterns":["x"]}` {
		t.Fatalf("config not preserved: %s", r.Config)
	}
}

func TestGuardrailStoreAdapter_PropagatesError(t *testing.T) {
	adapter := NewGuardrailStoreAdapter(&fakeGuardrailLister{err: errors.New("boom")})
	if _, err := adapter.ListEnabled(context.Background(), uuid.New()); err == nil {
		t.Fatal("expected error to propagate")
	}
}
