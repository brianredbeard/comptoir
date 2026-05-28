package aigateway

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redhat/chatplatform/pkg/aigateway/catalog"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// PoolQuerier is the subset of pgxpool.Pool methods needed by CatalogAdapter.
// Allows testing with pgxmock.
type PoolQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// CatalogAdapter implements runtime.Catalog by querying the database directly.
type CatalogAdapter struct {
	pool PoolQuerier
}

// NewCatalogAdapter creates a catalog adapter.
func NewCatalogAdapter(pool PoolQuerier) *CatalogAdapter {
	return &CatalogAdapter{pool: pool}
}

// ListModels returns the list of enabled models.
// Query pattern follows internal/chat/model_lister_adapter.go:22-27.
func (c *CatalogAdapter) ListModels(ctx context.Context) ([]core.ModelInfo, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT pm.model_id, pm.display_name, mp.name as provider_name
		FROM provider_models pm
		JOIN model_providers mp ON pm.provider_id = mp.id
		WHERE pm.is_enabled = true AND mp.is_enabled = true
		ORDER BY mp.name, pm.model_id
	`)
	if err != nil {
		return nil, fmt.Errorf("query enabled models: %w", err)
	}
	defer rows.Close()

	var models []core.ModelInfo
	for rows.Next() {
		var modelID, displayName, providerName string
		if err := rows.Scan(&modelID, &displayName, &providerName); err != nil {
			return nil, fmt.Errorf("scan model row: %w", err)
		}

		name := displayName
		if name == "" {
			name = modelID
		}

		models = append(models, core.ModelInfo{
			ID:       fmt.Sprintf("%s/%s", providerName, modelID),
			Name:     name,
			Provider: providerName,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate models: %w", err)
	}

	return models, nil
}

// GetModel returns detailed metadata for a specific model.
// Accepts composite provider/model ID (e.g., "gemini/models/gemini-2.5-flash").
// Returns core.ErrModelNotFound for nonexistent or unqualified models.
func (c *CatalogAdapter) GetModel(ctx context.Context, modelID string) (*core.ModelDetail, error) {
	provider, model := core.SplitModelID(modelID)
	if provider == "" {
		return nil, fmt.Errorf("unqualified model ID %q: %w", modelID, core.ErrModelNotFound)
	}

	var displayName, providerName, providerType string
	var supportsTools bool
	var maxContextTokens sql.NullInt32
	var createdAt sql.NullTime

	err := c.pool.QueryRow(ctx, `
		SELECT pm.model_id, pm.display_name, pm.supports_tools, pm.max_context_tokens,
		       pm.created_at, mp.name, mp.type
		FROM provider_models pm
		JOIN model_providers mp ON pm.provider_id = mp.id
		WHERE pm.model_id = $1 AND mp.name = $2
		  AND pm.is_enabled = true AND mp.is_enabled = true
	`, model, provider).Scan(
		&model, // model_id (overwrites input — but we reconstruct composite ID below)
		&displayName,
		&supportsTools,
		&maxContextTokens,
		&createdAt,
		&providerName,
		&providerType,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("model %q not found: %w", modelID, core.ErrModelNotFound)
		}
		return nil, fmt.Errorf("query model %q: %w", modelID, err)
	}

	name := displayName
	if name == "" {
		name = model
	}

	maxContext := 0
	if maxContextTokens.Valid {
		maxContext = int(maxContextTokens.Int32)
	}

	timestamp := int64(0)
	if createdAt.Valid {
		timestamp = createdAt.Time.Unix()
	}

	return &core.ModelDetail{
		ID:           modelID, // return the composite ID the caller passed
		Name:         name,
		Provider:     providerName,
		ProviderType: providerType,
		Capabilities: core.Capabilities{
			SupportsTools:    supportsTools,
			MaxContextTokens: maxContext,
		},
		CreatedAt: timestamp,
	}, nil
}

// ListFamilies returns all model families from the database.
// Maps DB UUIDs to catalog string IDs.
func (c *CatalogAdapter) ListFamilies(ctx context.Context) ([]catalog.LogicalModel, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT id, name, vendor, display_name
		FROM model_families
		ORDER BY vendor, name
	`)
	if err != nil {
		return nil, fmt.Errorf("query model families: %w", err)
	}
	defer rows.Close()

	var families []catalog.LogicalModel
	for rows.Next() {
		var id uuid.UUID
		var name, vendor, displayName string
		if err := rows.Scan(&id, &name, &vendor, &displayName); err != nil {
			return nil, fmt.Errorf("scan family row: %w", err)
		}

		families = append(families, catalog.LogicalModel{
			ID:          id.String(),
			Vendor:      vendor,
			DisplayName: displayName,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate families: %w", err)
	}

	return families, nil
}

// ListAliases returns all model aliases from the database.
// Maps DB UUIDs to catalog string IDs. Converts NULL offering_id/family_id to empty strings.
// Includes workspace_id for workspace-scoped resolution.
func (c *CatalogAdapter) ListAliases(ctx context.Context) ([]catalog.Alias, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT name, offering_id, family_id, workspace_id
		FROM model_aliases
		ORDER BY name
	`)
	if err != nil {
		return nil, fmt.Errorf("query model aliases: %w", err)
	}
	defer rows.Close()

	var aliases []catalog.Alias
	for rows.Next() {
		var name string
		var offeringID, familyID sql.NullString
		var workspaceID *uuid.UUID
		if err := rows.Scan(&name, &offeringID, &familyID, &workspaceID); err != nil {
			return nil, fmt.Errorf("scan alias row: %w", err)
		}

		alias := catalog.Alias{
			Name:           name,
			OfferingID:     "",
			LogicalModelID: "",
			WorkspaceID:    workspaceID,
		}
		if offeringID.Valid {
			alias.OfferingID = offeringID.String
		}
		if familyID.Valid {
			alias.LogicalModelID = familyID.String
		}

		aliases = append(aliases, alias)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate aliases: %w", err)
	}

	return aliases, nil
}

// ListOfferings returns all enabled offerings with family join.
// Maps DB UUIDs to catalog string IDs.
func (c *CatalogAdapter) ListOfferings(ctx context.Context) ([]catalog.Offering, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT pm.id, mp.name, pm.model_id, pm.display_name, pm.model_family_id, mf.name
		FROM provider_models pm
		JOIN model_providers mp ON pm.provider_id = mp.id
		LEFT JOIN model_families mf ON pm.model_family_id = mf.id
		WHERE pm.is_enabled = true AND mp.is_enabled = true
		ORDER BY mp.name, pm.model_id
	`)
	if err != nil {
		return nil, fmt.Errorf("query offerings: %w", err)
	}
	defer rows.Close()

	var offerings []catalog.Offering
	for rows.Next() {
		var id uuid.UUID
		var providerName, modelID, displayName string
		var familyID sql.NullString
		var familyName sql.NullString
		if err := rows.Scan(&id, &providerName, &modelID, &displayName, &familyID, &familyName); err != nil {
			return nil, fmt.Errorf("scan offering row: %w", err)
		}

		name := displayName
		if name == "" {
			name = modelID
		}

		logicalModelID := ""
		if familyID.Valid {
			logicalModelID = familyID.String
		}

		offerings = append(offerings, catalog.Offering{
			ID:              id.String(),
			ProviderName:    providerName,
			UpstreamModelID: modelID,
			LogicalModelID:  logicalModelID,
			DisplayName:     name,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate offerings: %w", err)
	}

	return offerings, nil
}

// BuildResolver loads all catalog data from DB and constructs a Resolver.
// Used at startup and on refresh to populate the in-memory resolver.
func (c *CatalogAdapter) BuildResolver(ctx context.Context) (*catalog.Resolver, error) {
	families, err := c.ListFamilies(ctx)
	if err != nil {
		return nil, fmt.Errorf("load families: %w", err)
	}

	offerings, err := c.ListOfferings(ctx)
	if err != nil {
		return nil, fmt.Errorf("load offerings: %w", err)
	}

	aliases, err := c.ListAliases(ctx)
	if err != nil {
		return nil, fmt.Errorf("load aliases: %w", err)
	}

	resolver := &catalog.Resolver{}
	resolver.LoadFromCatalog(families, offerings, aliases)

	return resolver, nil
}
