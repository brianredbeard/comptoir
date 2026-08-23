package usage

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/rebac"
)

// recordingChecker records WriteRelationships calls; other methods are no-ops.
type recordingChecker struct {
	writes []rebac.RelationshipUpdate
}

func (c *recordingChecker) Check(context.Context, rebac.CheckRequest) (bool, error) { return true, nil }
func (c *recordingChecker) LookupResources(context.Context, rebac.LookupRequest) (*rebac.LookupResult, error) {
	return &rebac.LookupResult{}, nil
}
func (c *recordingChecker) LookupSubjects(context.Context, rebac.LookupRequest) ([]string, error) {
	return nil, nil
}
func (c *recordingChecker) WriteRelationships(_ context.Context, u []rebac.RelationshipUpdate) error {
	c.writes = append(c.writes, u...)
	return nil
}
func (c *recordingChecker) ReadRelationships(context.Context, rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}
func (c *recordingChecker) CheckBulk(context.Context, []rebac.CheckRequest) ([]bool, error) {
	return nil, nil
}

// TestSeedGuardrailTuples_OnlyWorkspaceRelation guards against writing the
// invalid guardrail#admin@workspace tuple (SpiceDB rejects it; manage resolves
// via workspace->manage on the workspace tuple).
func TestSeedGuardrailTuples_OnlyWorkspaceRelation(t *testing.T) {
	checker := &recordingChecker{}
	h := &Handler{checker: checker}

	gID := uuid.New()
	wsID := uuid.New()
	if err := h.seedGuardrailTuples(context.Background(), gID, wsID); err != nil {
		t.Fatalf("seedGuardrailTuples: %v", err)
	}

	if len(checker.writes) != 1 {
		t.Fatalf("expected exactly 1 tuple (workspace only), got %d: %+v", len(checker.writes), checker.writes)
	}
	u := checker.writes[0]
	if u.ResourceType != "guardrail" || u.Relation != "workspace" || u.SubjectType != "workspace" || u.SubjectID != wsID.String() {
		t.Errorf("expected guardrail#workspace@workspace:%s, got %+v", wsID, u)
	}
	for _, w := range checker.writes {
		if w.Relation == "admin" && w.SubjectType == "workspace" {
			t.Errorf("must not write invalid admin@workspace tuple: %+v", w)
		}
	}
}
