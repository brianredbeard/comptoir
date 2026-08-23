package aigateway

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// spiceDBEscape is the escape prefix used by encodeSpiceDBID. It MUST itself be a
// character SpiceDB accepts in an ObjectId (see spiceDBObjectIDRegex in tests),
// otherwise every encoded ID containing a disallowed byte would be rejected on
// write. '=' is within SpiceDB's allowed set (a-zA-Z0-9/_|\-=+).
const spiceDBEscape = '='

// encodeSpiceDBID reversibly encodes a string for use as a SpiceDB ObjectId.
// SpiceDB allows: a-zA-Z0-9/_|\-=+ and *
// Uses '=' as escape prefix: disallowed chars become =XX (lowercase hex).
// The literal escape char is itself escaped (= becomes =3d) so the mapping stays
// reversible and alias-free, and every output byte is within the allowed set.
func encodeSpiceDBID(id string) string {
	var b strings.Builder
	for i := 0; i < len(id); i++ {
		c := id[i]
		if isSpiceDBSafe(c) && c != spiceDBEscape {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%c%02x", spiceDBEscape, c)
		}
	}
	return b.String()
}

// decodeSpiceDBID reverses encodeSpiceDBID.
func decodeSpiceDBID(encoded string) string {
	var b strings.Builder
	for i := 0; i < len(encoded); i++ {
		if encoded[i] == spiceDBEscape && i+2 < len(encoded) {
			hi := unhex(encoded[i+1])
			lo := unhex(encoded[i+2])
			if hi >= 0 && lo >= 0 {
				b.WriteByte(byte(hi<<4 | lo))
				i += 2
				continue
			}
		}
		b.WriteByte(encoded[i])
	}
	return b.String()
}

func isSpiceDBSafe(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	// SpiceDB's ObjectId charset is a-zA-Z0-9/_|-=+ and * (the `\-` in the regex
	// is an escaped hyphen, NOT a backslash — backslash is NOT allowed and must
	// be escaped like any other disallowed byte).
	case c == '/' || c == '_' || c == '-' || c == '|' || c == '=' || c == '+':
		return true
	default:
		return false
	}
}

func unhex(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c - 'a' + 10)
	default:
		return -1
	}
}

// EnsureGatewayTuples bootstraps all gateway resource relationship tuples in SpiceDB.
// Writes model, provider, model_deployment, gateway_endpoint, budget, and tool tuples from live DB state or defaults.
// knownTools is a list of tool function names that should have SpiceDB identity (from config).
// Idempotent — safe to call on every startup (check-before-write for endpoint/budget/tool).
func EnsureGatewayTuples(ctx context.Context, checker rebac.Checker, pool DBQuerier, knownTools []string) error {
	// Bootstrap models
	if err := ensureModelTuples(ctx, checker, pool); err != nil {
		return fmt.Errorf("bootstrap model tuples: %w", err)
	}

	// Bootstrap providers
	if err := ensureProviderTuples(ctx, checker, pool); err != nil {
		return fmt.Errorf("bootstrap provider tuples: %w", err)
	}

	// Bootstrap model_deployments
	if err := ensureDeploymentTuples(ctx, checker, pool); err != nil {
		return fmt.Errorf("bootstrap deployment tuples: %w", err)
	}

	// Bootstrap gateway_endpoints
	if err := ensureEndpointTuples(ctx, checker); err != nil {
		return fmt.Errorf("bootstrap gateway_endpoint tuples: %w", err)
	}

	// Bootstrap budgets
	if err := ensureBudgetTuples(ctx, checker, pool); err != nil {
		return fmt.Errorf("bootstrap budget tuples: %w", err)
	}

	// Bootstrap tools
	if err := ensureToolTuples(ctx, checker, knownTools); err != nil {
		return fmt.Errorf("bootstrap tool tuples: %w", err)
	}

	// Phase 9: Bootstrap gateway keys
	if err := ensureGatewayKeyTuples(ctx, checker, pool); err != nil {
		slog.Error("bootstrap gateway key tuples failed", "error", err)
		// Non-fatal — missing tuples = denied access (safe)
	}

	// Phase 9: Bootstrap guardrails
	if err := ensureGuardrailTuples(ctx, checker, pool); err != nil {
		slog.Error("bootstrap guardrail tuples failed", "error", err)
	}

	// Phase 9: Bootstrap agents
	if err := ensureAgentTuples(ctx, checker, pool); err != nil {
		slog.Error("bootstrap agent tuples failed", "error", err)
	}

	return nil
}

// ensureGatewayKeyTuples seeds SpiceDB tuples for existing enabled gateway keys.
func ensureGatewayKeyTuples(ctx context.Context, checker rebac.Checker, pool DBQuerier) error {
	rows, err := pool.Query(ctx, `SELECT id, workspace_id, owner_user_id FROM gateway_keys WHERE enabled = true`)
	if err != nil {
		errMsg := err.Error()
		if strings.Contains(errMsg, "does not exist") || strings.Contains(errMsg, "relation") {
			slog.Info("gateway_keys table not found — skipping bootstrap")
			return nil
		}
		return fmt.Errorf("query gateway keys: %w", err)
	}
	defer rows.Close()

	var updates []rebac.RelationshipUpdate
	for rows.Next() {
		var keyID, wsID, ownerID string
		if err := rows.Scan(&keyID, &wsID, &ownerID); err != nil {
			return fmt.Errorf("scan gateway key: %w", err)
		}

		// Check if workspace relation already exists
		existing, readErr := checker.ReadRelationships(ctx, rebac.ReadRelationshipsRequest{
			ResourceType: "gateway_key",
			ResourceID:   keyID,
			Relation:     "workspace",
		})
		if readErr != nil {
			slog.Warn("failed to read gateway key tuples", "key_id", keyID, "error", readErr)
			continue
		}
		if len(existing) > 0 {
			continue
		}

		updates = append(updates,
			rebac.RelationshipUpdate{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "gateway_key",
				ResourceID:   keyID,
				Relation:     "workspace",
				SubjectType:  "workspace",
				SubjectID:    wsID,
			},
			rebac.RelationshipUpdate{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "gateway_key",
				ResourceID:   keyID,
				Relation:     "owner",
				SubjectType:  "user",
				SubjectID:    ownerID,
			},
		)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate gateway keys: %w", err)
	}

	if len(updates) > 0 {
		if err := checker.WriteRelationships(ctx, updates); err != nil {
			return fmt.Errorf("write gateway key tuples: %w", err)
		}
		slog.Info("bootstrapped gateway key tuples", "count", len(updates))
	}
	return nil
}

// ensureGuardrailTuples seeds SpiceDB tuples for existing enabled guardrails.
func ensureGuardrailTuples(ctx context.Context, checker rebac.Checker, pool DBQuerier) error {
	rows, err := pool.Query(ctx, `SELECT id, workspace_id FROM guardrails WHERE enabled = true`)
	if err != nil {
		errMsg := err.Error()
		if strings.Contains(errMsg, "does not exist") || strings.Contains(errMsg, "relation") {
			slog.Info("guardrails table not found — skipping bootstrap")
			return nil
		}
		return fmt.Errorf("query guardrails: %w", err)
	}
	defer rows.Close()

	var updates []rebac.RelationshipUpdate
	for rows.Next() {
		var guardrailID, wsID string
		if err := rows.Scan(&guardrailID, &wsID); err != nil {
			return fmt.Errorf("scan guardrail: %w", err)
		}

		existing, readErr := checker.ReadRelationships(ctx, rebac.ReadRelationshipsRequest{
			ResourceType: "guardrail",
			ResourceID:   guardrailID,
			Relation:     "workspace",
		})
		if readErr != nil {
			slog.Warn("failed to read guardrail tuples", "guardrail_id", guardrailID, "error", readErr)
			continue
		}
		if len(existing) > 0 {
			continue
		}

		// Only the workspace relation is written. guardrail#manage resolves via
		// `workspace->manage` on this tuple, so no admin tuple is needed — and an
		// admin@workspace tuple is invalid anyway (the admin relation only permits
		// user | service_account | team#member, not workspace subjects).
		updates = append(updates,
			rebac.RelationshipUpdate{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "guardrail",
				ResourceID:   guardrailID,
				Relation:     "workspace",
				SubjectType:  "workspace",
				SubjectID:    wsID,
			},
		)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate guardrails: %w", err)
	}

	if len(updates) > 0 {
		if err := checker.WriteRelationships(ctx, updates); err != nil {
			return fmt.Errorf("write guardrail tuples: %w", err)
		}
		slog.Info("bootstrapped guardrail tuples", "count", len(updates))
	}
	return nil
}

// ensureAgentTuples seeds SpiceDB tuples for existing agent blueprints and installs.
func ensureAgentTuples(ctx context.Context, checker rebac.Checker, pool DBQuerier) error {
	// Bootstrap blueprints
	bpRows, err := pool.Query(ctx, `SELECT id, workspace_id FROM agent_blueprints`)
	if err != nil {
		errMsg := err.Error()
		if strings.Contains(errMsg, "does not exist") || strings.Contains(errMsg, "relation") {
			slog.Info("agent_blueprints table not found — skipping bootstrap")
			return nil
		}
		return fmt.Errorf("query agent blueprints: %w", err)
	}
	defer bpRows.Close()

	var updates []rebac.RelationshipUpdate
	for bpRows.Next() {
		var bpID, wsID string
		if err := bpRows.Scan(&bpID, &wsID); err != nil {
			return fmt.Errorf("scan blueprint: %w", err)
		}

		existing, readErr := checker.ReadRelationships(ctx, rebac.ReadRelationshipsRequest{
			ResourceType: "agent",
			ResourceID:   bpID,
			Relation:     "workspace",
		})
		if readErr != nil || len(existing) > 0 {
			continue
		}

		updates = append(updates, rebac.RelationshipUpdate{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "agent",
			ResourceID:   bpID,
			Relation:     "workspace",
			SubjectType:  "workspace",
			SubjectID:    wsID,
		})
	}
	if err := bpRows.Err(); err != nil {
		return fmt.Errorf("iterate blueprints: %w", err)
	}

	// Bootstrap installs
	instRows, err := pool.Query(ctx, `SELECT id, workspace_id FROM agent_installs`)
	if err != nil {
		return fmt.Errorf("query agent installs: %w", err)
	}
	defer instRows.Close()

	for instRows.Next() {
		var instID, wsID string
		if err := instRows.Scan(&instID, &wsID); err != nil {
			return fmt.Errorf("scan install: %w", err)
		}

		existing, readErr := checker.ReadRelationships(ctx, rebac.ReadRelationshipsRequest{
			ResourceType: "agent",
			ResourceID:   instID,
			Relation:     "workspace",
		})
		if readErr != nil || len(existing) > 0 {
			continue
		}

		updates = append(updates, rebac.RelationshipUpdate{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "agent",
			ResourceID:   instID,
			Relation:     "workspace",
			SubjectType:  "workspace",
			SubjectID:    wsID,
		})
	}
	if err := instRows.Err(); err != nil {
		return fmt.Errorf("iterate installs: %w", err)
	}

	if len(updates) > 0 {
		if err := checker.WriteRelationships(ctx, updates); err != nil {
			return fmt.Errorf("write agent tuples: %w", err)
		}
		slog.Info("bootstrapped agent tuples", "count", len(updates))
	}
	return nil
}

// ensureModelTuples writes model#user_access tuples for all enabled models.
func ensureModelTuples(ctx context.Context, checker rebac.Checker, pool DBQuerier) error {
	rows, err := pool.Query(ctx, `
		SELECT DISTINCT pm.model_id, mp.name
		FROM provider_models pm
		JOIN model_providers mp ON pm.provider_id = mp.id
		WHERE pm.is_enabled = true AND mp.is_enabled = true
	`)
	if err != nil {
		return fmt.Errorf("query models: %w", err)
	}
	defer rows.Close()

	var updates []rebac.RelationshipUpdate
	seen := make(map[string]bool)
	for rows.Next() {
		var modelID, providerName string
		if err := rows.Scan(&modelID, &providerName); err != nil {
			return fmt.Errorf("scan model: %w", err)
		}

		// Composite model ID as SpiceDB resource (sanitized for SpiceDB ObjectId regex)
		compositeID := encodeSpiceDBID(providerName + "/" + modelID)
		if seen[compositeID] {
			continue
		}
		seen[compositeID] = true

		updates = append(updates, rebac.RelationshipUpdate{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "model",
			ResourceID:   compositeID,
			Relation:     "user_access",
			SubjectType:  "user",
			SubjectID:    "*",
		})
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate models: %w", err)
	}

	if len(updates) > 0 {
		if err := checker.WriteRelationships(ctx, updates); err != nil {
			return fmt.Errorf("write model tuples: %w", err)
		}
		slog.Info("bootstrapped model tuples", "count", len(updates))
	}
	return nil
}

// ensureProviderTuples writes provider#user_access tuples for all enabled providers.
func ensureProviderTuples(ctx context.Context, checker rebac.Checker, pool DBQuerier) error {
	rows, err := pool.Query(ctx, `
		SELECT name FROM model_providers WHERE is_enabled = true
	`)
	if err != nil {
		return fmt.Errorf("query providers: %w", err)
	}
	defer rows.Close()

	var updates []rebac.RelationshipUpdate
	for rows.Next() {
		var providerName string
		if err := rows.Scan(&providerName); err != nil {
			return fmt.Errorf("scan provider: %w", err)
		}

		updates = append(updates, rebac.RelationshipUpdate{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "provider",
			ResourceID:   encodeSpiceDBID(providerName),
			Relation:     "user_access",
			SubjectType:  "user",
			SubjectID:    "*",
		})
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate providers: %w", err)
	}

	if len(updates) > 0 {
		if err := checker.WriteRelationships(ctx, updates); err != nil {
			return fmt.Errorf("write provider tuples: %w", err)
		}
		slog.Info("bootstrapped provider tuples", "count", len(updates))
	}
	return nil
}

// ensureDeploymentTuples writes model_deployment relationship tuples.
func ensureDeploymentTuples(ctx context.Context, checker rebac.Checker, pool DBQuerier) error {
	rows, err := pool.Query(ctx, `
		SELECT pm.id, mp.name
		FROM provider_models pm
		JOIN model_providers mp ON pm.provider_id = mp.id
		WHERE pm.is_enabled = true AND mp.is_enabled = true
	`)
	if err != nil {
		return fmt.Errorf("query provider_models: %w", err)
	}
	defer rows.Close()

	var updates []rebac.RelationshipUpdate
	for rows.Next() {
		var deploymentID, providerName string
		if err := rows.Scan(&deploymentID, &providerName); err != nil {
			return fmt.Errorf("scan deployment: %w", err)
		}

		updates = append(updates,
			rebac.RelationshipUpdate{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "model_deployment",
				ResourceID:   deploymentID,
				Relation:     "provider",
				SubjectType:  "provider",
				SubjectID:    encodeSpiceDBID(providerName),
			},
			rebac.RelationshipUpdate{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "model_deployment",
				ResourceID:   deploymentID,
				Relation:     "user_access",
				SubjectType:  "user",
				SubjectID:    "*",
			},
		)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate deployments: %w", err)
	}

	if len(updates) == 0 {
		slog.Info("no enabled deployments — skipping model_deployment tuple bootstrap")
		return nil
	}

	if err := checker.WriteRelationships(ctx, updates); err != nil {
		return fmt.Errorf("write model_deployment tuples: %w", err)
	}

	slog.Info("bootstrapped model_deployment tuples", "count", len(updates)/2)
	return nil
}

// ensureEndpointTuples seeds gateway_endpoint#invoker tuples for well-known endpoints.
// Uses fixed endpoint IDs from pkg/aigateway/core.AllEndpointIDs().
// Check-before-write: only seeds if no invoker relations exist for the endpoint.
// This allows manual revocation to persist across restarts.
func ensureEndpointTuples(ctx context.Context, checker rebac.Checker) error {
	var updates []rebac.RelationshipUpdate
	for _, ep := range core.AllEndpointIDs() {
		endpointID := ep.String()

		// Check if invoker relations already exist — skip if so (preserves manual revocations)
		// On read error: skip this endpoint entirely (fail-closed — don't overwrite unknown state)
		existing, err := checker.ReadRelationships(ctx, rebac.ReadRelationshipsRequest{
			ResourceType: "gateway_endpoint",
			ResourceID:   endpointID,
			Relation:     "invoker",
		})
		if err != nil {
			slog.Warn("failed to read endpoint tuples, skipping (fail-closed)", "endpoint_id", endpointID, "error", err)
			continue
		}
		if len(existing) > 0 {
			slog.Debug("endpoint invoker tuples already exist, skipping", "endpoint_id", endpointID, "count", len(existing))
			continue
		}

		// No existing tuples — seed wildcard access for dev
		updates = append(updates,
			rebac.RelationshipUpdate{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "gateway_endpoint",
				ResourceID:   endpointID,
				Relation:     "invoker",
				SubjectType:  "user",
				SubjectID:    "*",
			},
			rebac.RelationshipUpdate{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "gateway_endpoint",
				ResourceID:   endpointID,
				Relation:     "invoker",
				SubjectType:  "service_account",
				SubjectID:    "*",
			},
		)
	}

	if len(updates) == 0 {
		slog.Info("gateway_endpoint tuples already seeded — no changes")
		return nil
	}

	if err := checker.WriteRelationships(ctx, updates); err != nil {
		return fmt.Errorf("write gateway_endpoint tuples: %w", err)
	}

	slog.Info("bootstrapped gateway_endpoint tuples", "count", len(updates))
	return nil
}

// ensureBudgetTuples writes budget#consumer tuples.
// Uses workspace UUIDs as budget resource IDs (budget-<workspace-uuid> convention).
// No budgets table exists yet, so we seed per-workspace budgets from workspaces table.
func ensureBudgetTuples(ctx context.Context, checker rebac.Checker, pool DBQuerier) error {
	// Query all workspaces for budget tuple seeding
	rows, err := pool.Query(ctx, `
		SELECT id FROM workspaces
	`)
	if err != nil {
		// Check if it's a "relation does not exist" error (table not found)
		errMsg := err.Error()
		if strings.Contains(errMsg, "does not exist") || strings.Contains(errMsg, "relation") {
			slog.Info("workspaces table not found — skipping budget tuple bootstrap")
			return nil
		}
		// Transient/permission errors should fail startup so the problem is visible
		return fmt.Errorf("query workspaces for budget bootstrap: %w", err)
	}
	defer rows.Close()

	var updates []rebac.RelationshipUpdate
	for rows.Next() {
		var workspaceID string
		if err := rows.Scan(&workspaceID); err != nil {
			return fmt.Errorf("scan workspace: %w", err)
		}

		// Budget resource ID follows convention: budget-<workspace-uuid>
		budgetID := "budget-" + workspaceID

		// Task 10: Remove old wildcard consumer tuples from pre-Task-10 deployments
		// Old schema used budget#consumer@user:* and budget#consumer@service_account:*
		// New schema uses budget#workspace and workspace->invoke_gateway for member access
		oldConsumerTuples, readErr := checker.ReadRelationships(ctx, rebac.ReadRelationshipsRequest{
			ResourceType: "budget",
			ResourceID:   budgetID,
			Relation:     "consumer",
		})
		if readErr != nil {
			// Fail-closed: if we can't read old tuples, we can't verify they're cleaned up
			return fmt.Errorf("failed to read old consumer tuples for %s: %w", budgetID, readErr)
		}
			var deletions []rebac.RelationshipUpdate
			for _, tuple := range oldConsumerTuples {
				if tuple.SubjectID == "*" {
					// Wildcard consumer tuple — delete it
					deletions = append(deletions, rebac.RelationshipUpdate{
						Operation:    rebac.RelationshipDelete,
						ResourceType: "budget",
						ResourceID:   budgetID,
						Relation:     "consumer",
						SubjectType:  tuple.SubjectType,
						SubjectID:    "*",
					})
				}
			}
		if len(deletions) > 0 {
			if err := checker.WriteRelationships(ctx, deletions); err != nil {
				// Fail-closed: old wildcard grants are a security hole — don't continue if cleanup fails
				return fmt.Errorf("failed to delete old wildcard consumer tuples for %s: %w", budgetID, err)
			}
			slog.Info("deleted old wildcard consumer tuples", "budget_id", budgetID, "count", len(deletions))
		}

		// Check-before-write: skip if workspace and admin relations already exist
		existing, readErr := checker.ReadRelationships(ctx, rebac.ReadRelationshipsRequest{
			ResourceType: "budget",
			ResourceID:   budgetID,
			Relation:     "workspace",
		})
		if readErr != nil {
			slog.Warn("failed to read budget workspace relation, skipping (fail-closed)", "budget_id", budgetID, "error", readErr)
			continue
		}
		if len(existing) > 0 {
			// workspace relation exists — assume admin relation also exists
			continue
		}

		// Write both workspace and admin relations for workspace budgets
		// workspace relation: enables arrow-based permission resolution (workspace->invoke_gateway)
		// admin relation: grants management permissions
		updates = append(updates,
			rebac.RelationshipUpdate{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "budget",
				ResourceID:   budgetID,
				Relation:     "workspace",
				SubjectType:  "workspace",
				SubjectID:    workspaceID,
			},
			rebac.RelationshipUpdate{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "budget",
				ResourceID:   budgetID,
				Relation:     "admin",
				SubjectType:  "workspace",
				SubjectID:    workspaceID,
			},
		)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate workspaces: %w", err)
	}

	if len(updates) == 0 {
		slog.Info("no workspaces — skipping budget tuple bootstrap")
		return nil
	}

	if err := checker.WriteRelationships(ctx, updates); err != nil {
		return fmt.Errorf("write budget tuples: %w", err)
	}

	slog.Info("bootstrapped budget tuples", "count", len(updates))
	return nil
}

// ensureToolTuples seeds tool#user_access tuples for known tools from config.
// Tool identity source: CHATPLATFORM_KNOWN_TOOLS env var (comma-separated function names).
// Check-before-write: only seeds if no user_access relations exist for the tool.
// When empty, no tool resources are seeded — ToolUseStage in ModeLog will observe
// denials without blocking; in ModeEnforce, all tools are denied until configured.
func ensureToolTuples(ctx context.Context, checker rebac.Checker, knownTools []string) error {
	if len(knownTools) == 0 {
		slog.Info("no known tools configured — tool tuple bootstrap skipped (set CHATPLATFORM_KNOWN_TOOLS)")
		return nil
	}

	var updates []rebac.RelationshipUpdate
	for _, toolName := range knownTools {
		toolID := encodeSpiceDBID(strings.ToLower(strings.TrimSpace(toolName)))
		if toolID == "" {
			continue
		}

		// Check-before-write: skip if user_access relations already exist
		// On read error: skip (fail-closed — don't overwrite unknown state)
		existing, err := checker.ReadRelationships(ctx, rebac.ReadRelationshipsRequest{
			ResourceType: "tool",
			ResourceID:   toolID,
			Relation:     "user_access",
		})
		if err != nil {
			slog.Warn("failed to read tool tuples, skipping (fail-closed)", "tool", toolID, "error", err)
			continue
		}
		if len(existing) > 0 {
			continue
		}

		updates = append(updates, rebac.RelationshipUpdate{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "tool",
			ResourceID:   toolID,
			Relation:     "user_access",
			SubjectType:  "user",
			SubjectID:    "*",
		})
	}

	if len(updates) == 0 {
		slog.Info("tool tuples already seeded or no new tools", "known_tools", len(knownTools))
		return nil
	}

	if err := checker.WriteRelationships(ctx, updates); err != nil {
		return fmt.Errorf("write tool tuples: %w", err)
	}

	slog.Info("bootstrapped tool tuples", "count", len(updates), "tools", knownTools)
	return nil
}
