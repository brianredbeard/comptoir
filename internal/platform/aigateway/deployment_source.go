package aigateway

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// DBQuerier is the subset of pgxpool.Pool used by gateway DB adapters.
// Satisfied by *pgxpool.Pool and pgxmock for testing.
type DBQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// DBDeploymentSource implements router.DeploymentSource using provider_models/model_providers tables.
type DBDeploymentSource struct {
	pool DBQuerier
}

// NewDBDeploymentSource creates a deployment source backed by PostgreSQL.
func NewDBDeploymentSource(pool DBQuerier) *DBDeploymentSource {
	return &DBDeploymentSource{pool: pool}
}

// ListCandidates returns enabled deployments matching the provider and model ID.
func (s *DBDeploymentSource) ListCandidates(ctx context.Context, providerName, modelID string) ([]core.Deployment, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT pm.id, pm.model_id, pm.display_name, pm.is_enabled,
		       pm.cost_per_input_token, pm.cost_per_output_token, pm.supports_tools,
		       mp.id, mp.name, mp.type
		FROM provider_models pm
		JOIN model_providers mp ON pm.provider_id = mp.id
		WHERE pm.model_id = $1 AND mp.name = $2
		  AND pm.is_enabled = true AND mp.is_enabled = true
		ORDER BY pm.model_id, pm.id
	`, modelID, providerName)
	if err != nil {
		return nil, fmt.Errorf("query deployments: %w", err)
	}
	defer rows.Close()

	var deployments []core.Deployment
	for rows.Next() {
		var d core.Deployment
		var costIn, costOut *float64
		if err := rows.Scan(
			&d.ID, &d.ModelID, &d.DisplayName, &d.Enabled,
			&costIn, &costOut, &d.SupportsTools,
			&d.ProviderID, &d.ProviderName, &d.ProviderType,
		); err != nil {
			return nil, fmt.Errorf("scan deployment: %w", err)
		}
		if costIn != nil {
			d.CostPerInputToken = *costIn
		}
		if costOut != nil {
			d.CostPerOutputToken = *costOut
		}
		deployments = append(deployments, d)
	}
	return deployments, rows.Err()
}
