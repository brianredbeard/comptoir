//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/platform/aigateway"
	"github.com/redhat/chatplatform/internal/usage"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/policy"
	"github.com/stretchr/testify/require"
)

// TestGuardrailEnforcement_EndToEnd verifies the full wired chain — a guardrail
// row persisted via the real store is loaded by the adapter, compiled by the
// stage, and enforced by a real policy pipeline. This is the runtime protection
// that was previously dead (the stage was never wired and the store never set).
func TestGuardrailEnforcement_EndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool := requireDB(t, ctx)
	defer pool.Close()

	// Fixture: a workspace to scope the guardrail to.
	var wsID uuid.UUID
	err := pool.QueryRow(ctx, `INSERT INTO workspaces (name, owner_id) VALUES ($1, $2) RETURNING id`,
		"guardrail-e2e-"+uuid.NewString(), nil).Scan(&wsID)
	require.NoError(t, err, "create workspace fixture")

	store := usage.NewGuardrailStore(pool)
	g := &usage.Guardrail{
		WorkspaceID: wsID,
		Name:        "block-forbidden",
		RuleType:    "content_filter",
		Config:      json.RawMessage(`{"patterns":["(?i)forbidden"]}`),
		Action:      "block",
		Priority:    1,
		Enabled:     true,
	}
	require.NoError(t, store.Create(ctx, g), "seed guardrail")

	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM guardrails WHERE id = $1`, g.ID)
		_, _ = pool.Exec(bg, `DELETE FROM workspaces WHERE id = $1`, wsID)
	})

	// Build the real pipeline exactly as production wires it: store -> adapter
	// -> stage -> preflight pipeline.
	stage := aigateway.NewGuardrailStage(aigateway.NewGuardrailStoreAdapter(store))
	pipeline := policy.NewPipeline(policy.WithPreflightStages(stage))

	principal := core.Principal{ID: uuid.New(), SubjectType: core.SubjectTypeUser}

	t.Run("blocks a request matching a block rule", func(t *testing.T) {
		err := pipeline.EvaluatePreflight(ctx, &policy.Request{
			Principal:    principal,
			WorkspaceID:  &wsID,
			UserMessages: []string{"this content is FORBIDDEN"},
		})
		require.Error(t, err)
		require.True(t, errors.Is(err, core.ErrGuardrailViolation), "expected guardrail violation, got %v", err)
	})

	t.Run("allows a request that matches no rule", func(t *testing.T) {
		// A different workspace with no guardrails — avoids the stage's per-workspace cache.
		var otherWS uuid.UUID
		require.NoError(t, pool.QueryRow(ctx, `INSERT INTO workspaces (name, owner_id) VALUES ($1, $2) RETURNING id`,
			"guardrail-e2e-clean-"+uuid.NewString(), nil).Scan(&otherWS))
		t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM workspaces WHERE id = $1`, otherWS) })

		err := pipeline.EvaluatePreflight(ctx, &policy.Request{
			Principal:    principal,
			WorkspaceID:  &otherWS,
			UserMessages: []string{"perfectly fine content"},
		})
		require.NoError(t, err)
	})
}
