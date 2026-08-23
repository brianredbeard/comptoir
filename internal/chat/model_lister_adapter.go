package chat

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// DBModelLister queries enabled models directly from the database
type DBModelLister struct {
	pool AttachmentPoolInterface // interface (not concrete pool) so tests can inject a mock
}

// NewDBModelLister creates a model lister backed by the database
func NewDBModelLister(pool *pgxpool.Pool) *DBModelLister {
	return &DBModelLister{pool: pool}
}

// ListEnabledModels returns enabled models formatted for the model picker
func (l *DBModelLister) ListEnabledModels(ctx context.Context) ([]*EnabledModelResponse, error) {
	rows, err := l.pool.Query(ctx, `
		SELECT pm.model_id, pm.display_name, mp.name as provider_name
		FROM provider_models pm
		JOIN model_providers mp ON pm.provider_id = mp.id
		WHERE pm.is_enabled = true AND mp.is_enabled = true
		ORDER BY mp.name, pm.model_id
	`)
	if err != nil {
		return nil, fmt.Errorf("list enabled models: %w", err)
	}
	defer rows.Close()

	var models []*EnabledModelResponse
	for rows.Next() {
		var modelID, displayName, providerName string
		if err := rows.Scan(&modelID, &displayName, &providerName); err != nil {
			return nil, err
		}
		name := displayName
		if name == "" {
			name = modelID
		}
		models = append(models, &EnabledModelResponse{
			ID:       fmt.Sprintf("%s/%s", providerName, modelID),
			Name:     name,
			Provider: providerName,
		})
	}
	return models, rows.Err()
}
