package aigateway

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/redhat/chatplatform/internal/rebac"
)

// sanitizeSpiceDBID replaces characters not allowed in SpiceDB ObjectId.
// SpiceDB allows: a-zA-Z0-9/_|\-=+ and *
// Common offenders: dots (version numbers), colons (OCI tags), spaces (display names used as provider names).
func sanitizeSpiceDBID(id string) string {
	var b strings.Builder
	for _, c := range id {
		switch {
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9'):
			b.WriteRune(c)
		case c == '/' || c == '_' || c == '-' || c == '|' || c == '\\' || c == '=' || c == '+':
			b.WriteRune(c)
		default:
			b.WriteRune('_')
		}
	}
	return b.String()
}

// EnsureGatewayTuples bootstraps all gateway resource relationship tuples in SpiceDB.
// Writes model, provider, and model_deployment tuples from live DB state.
// Idempotent — safe to call on every startup.
func EnsureGatewayTuples(ctx context.Context, checker rebac.Checker, pool DBQuerier) error {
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
		compositeID := sanitizeSpiceDBID(providerName + "/" + modelID)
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
			ResourceID:   sanitizeSpiceDBID(providerName),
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
				SubjectID:    sanitizeSpiceDBID(providerName),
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
