package agents

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redhat/chatplatform/pkg/models"
)

func (s *Store) CreateInterface(ctx context.Context, iface *models.WorkspaceInterface) error {
	return s.pool.QueryRow(ctx, `
		INSERT INTO workspace_interfaces (workspace_id, blueprint_version_id, slug, name, description, status, invocation_mode, auth_policy, exposure_policy, input_schema, output_schema, a2a_overrides)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		RETURNING id, created_at, updated_at
	`, iface.WorkspaceID, iface.BlueprintVersionID, iface.Slug, iface.Name, iface.Description, iface.Status, iface.InvocationMode, iface.AuthPolicy, iface.ExposurePolicy, iface.InputSchema, iface.OutputSchema, iface.A2AOverrides).
		Scan(&iface.ID, &iface.CreatedAt, &iface.UpdatedAt)
}

func (s *Store) GetInterface(ctx context.Context, workspaceID, id uuid.UUID) (*models.WorkspaceInterface, error) {
	iface := &models.WorkspaceInterface{}
	err := s.pool.QueryRow(ctx, `
		SELECT wi.id, wi.workspace_id, wi.blueprint_version_id, wi.slug, wi.name, wi.description, wi.status, wi.invocation_mode, wi.auth_policy, wi.exposure_policy, wi.input_schema, wi.output_schema, wi.a2a_overrides, wi.created_at, wi.updated_at,
		       b.name AS blueprint_name, b.slug AS blueprint_slug, v.version AS version_string, w.name AS workspace_name
		FROM workspace_interfaces wi
		JOIN agent_blueprint_versions v ON wi.blueprint_version_id = v.id
		JOIN agent_blueprints b ON v.blueprint_id = b.id
		JOIN workspaces w ON wi.workspace_id = w.id
		WHERE wi.id = $1 AND wi.workspace_id = $2
	`, id, workspaceID).Scan(
		&iface.ID, &iface.WorkspaceID, &iface.BlueprintVersionID, &iface.Slug, &iface.Name, &iface.Description,
		&iface.Status, &iface.InvocationMode, &iface.AuthPolicy, &iface.ExposurePolicy,
		&iface.InputSchema, &iface.OutputSchema, &iface.A2AOverrides, &iface.CreatedAt, &iface.UpdatedAt,
		&iface.BlueprintName, &iface.BlueprintSlug, &iface.VersionString, &iface.WorkspaceName,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get interface: %w", err)
	}
	return iface, nil
}

func (s *Store) GetInterfaceBySlug(ctx context.Context, workspaceID uuid.UUID, slug string) (*models.WorkspaceInterface, error) {
	iface := &models.WorkspaceInterface{}
	err := s.pool.QueryRow(ctx, `
		SELECT wi.id, wi.workspace_id, wi.blueprint_version_id, wi.slug, wi.name, wi.description, wi.status, wi.invocation_mode, wi.auth_policy, wi.exposure_policy, wi.input_schema, wi.output_schema, wi.a2a_overrides, wi.created_at, wi.updated_at,
		       b.name AS blueprint_name, b.slug AS blueprint_slug, v.version AS version_string, w.name AS workspace_name
		FROM workspace_interfaces wi
		JOIN agent_blueprint_versions v ON wi.blueprint_version_id = v.id
		JOIN agent_blueprints b ON v.blueprint_id = b.id
		JOIN workspaces w ON wi.workspace_id = w.id
		WHERE wi.slug = $1 AND wi.workspace_id = $2
	`, slug, workspaceID).Scan(
		&iface.ID, &iface.WorkspaceID, &iface.BlueprintVersionID, &iface.Slug, &iface.Name, &iface.Description,
		&iface.Status, &iface.InvocationMode, &iface.AuthPolicy, &iface.ExposurePolicy,
		&iface.InputSchema, &iface.OutputSchema, &iface.A2AOverrides, &iface.CreatedAt, &iface.UpdatedAt,
		&iface.BlueprintName, &iface.BlueprintSlug, &iface.VersionString, &iface.WorkspaceName,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get interface by slug: %w", err)
	}
	return iface, nil
}

func (s *Store) GetInterfaceByVersionID(ctx context.Context, versionID uuid.UUID) (*models.WorkspaceInterface, error) {
	iface := &models.WorkspaceInterface{}
	err := s.pool.QueryRow(ctx, `
		SELECT wi.id, wi.workspace_id, wi.blueprint_version_id, wi.slug, wi.name, wi.description, wi.status, wi.invocation_mode, wi.auth_policy, wi.exposure_policy, wi.input_schema, wi.output_schema, wi.a2a_overrides, wi.created_at, wi.updated_at,
		       b.name AS blueprint_name, b.slug AS blueprint_slug, v.version AS version_string, w.name AS workspace_name
		FROM workspace_interfaces wi
		JOIN agent_blueprint_versions v ON wi.blueprint_version_id = v.id
		JOIN agent_blueprints b ON v.blueprint_id = b.id
		JOIN workspaces w ON wi.workspace_id = w.id
		WHERE wi.blueprint_version_id = $1
	`, versionID).Scan(
		&iface.ID, &iface.WorkspaceID, &iface.BlueprintVersionID, &iface.Slug, &iface.Name, &iface.Description,
		&iface.Status, &iface.InvocationMode, &iface.AuthPolicy, &iface.ExposurePolicy,
		&iface.InputSchema, &iface.OutputSchema, &iface.A2AOverrides, &iface.CreatedAt, &iface.UpdatedAt,
		&iface.BlueprintName, &iface.BlueprintSlug, &iface.VersionString, &iface.WorkspaceName,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get interface by version: %w", err)
	}
	return iface, nil
}

func (s *Store) ListInterfacesByWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]*models.WorkspaceInterface, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT wi.id, wi.workspace_id, wi.blueprint_version_id, wi.slug, wi.name, wi.description, wi.status, wi.invocation_mode, wi.auth_policy, wi.exposure_policy, wi.input_schema, wi.output_schema, wi.a2a_overrides, wi.created_at, wi.updated_at,
		       b.name AS blueprint_name, b.slug AS blueprint_slug, v.version AS version_string, w.name AS workspace_name
		FROM workspace_interfaces wi
		JOIN agent_blueprint_versions v ON wi.blueprint_version_id = v.id
		JOIN agent_blueprints b ON v.blueprint_id = b.id
		JOIN workspaces w ON wi.workspace_id = w.id
		WHERE wi.workspace_id = $1
		ORDER BY wi.created_at DESC
	`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list interfaces: %w", err)
	}
	defer rows.Close()

	var interfaces []*models.WorkspaceInterface
	for rows.Next() {
		iface := &models.WorkspaceInterface{}
		if err := rows.Scan(
			&iface.ID, &iface.WorkspaceID, &iface.BlueprintVersionID, &iface.Slug, &iface.Name, &iface.Description,
			&iface.Status, &iface.InvocationMode, &iface.AuthPolicy, &iface.ExposurePolicy,
			&iface.InputSchema, &iface.OutputSchema, &iface.A2AOverrides, &iface.CreatedAt, &iface.UpdatedAt,
			&iface.BlueprintName, &iface.BlueprintSlug, &iface.VersionString, &iface.WorkspaceName,
		); err != nil {
			return nil, fmt.Errorf("scan interface: %w", err)
		}
		interfaces = append(interfaces, iface)
	}
	return interfaces, rows.Err()
}

func (s *Store) UpdateInterface(ctx context.Context, workspaceID, id uuid.UUID, name, description, status, invocationMode, exposurePolicy string, authPolicy, inputSchema, outputSchema, a2aOverrides []byte) error {
	result, err := s.pool.Exec(ctx, `
		UPDATE workspace_interfaces
		SET name = $3, description = $4, status = $5, invocation_mode = $6, exposure_policy = $7,
		    auth_policy = $8, input_schema = $9, output_schema = $10, a2a_overrides = $11, updated_at = NOW()
		WHERE id = $1 AND workspace_id = $2
	`, id, workspaceID, name, description, status, invocationMode, exposurePolicy, authPolicy, inputSchema, outputSchema, a2aOverrides)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("interface not found or access denied")
	}
	return nil
}

func (s *Store) DeleteInterface(ctx context.Context, workspaceID, id uuid.UUID) error {
	result, err := s.pool.Exec(ctx, `
		DELETE FROM workspace_interfaces
		WHERE id = $1 AND workspace_id = $2
	`, id, workspaceID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("interface not found or access denied")
	}
	return nil
}

func (s *Store) ListCatalogInterfaces(ctx context.Context, userWorkspaceIDs []uuid.UUID) ([]*models.WorkspaceInterface, error) {
	if len(userWorkspaceIDs) == 0 {
		// User has no workspaces or ReBAC lookup failed — return org+public interfaces
		return s.listOrgAndPublicInterfaces(ctx)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT wi.id, wi.workspace_id, wi.blueprint_version_id, wi.slug, wi.name, wi.description, wi.status, wi.invocation_mode, wi.auth_policy, wi.exposure_policy, wi.input_schema, wi.output_schema, wi.a2a_overrides, wi.created_at, wi.updated_at,
		       b.name AS blueprint_name, b.slug AS blueprint_slug, v.version AS version_string, w.name AS workspace_name
		FROM workspace_interfaces wi
		JOIN agent_blueprint_versions v ON wi.blueprint_version_id = v.id
		JOIN agent_blueprints b ON v.blueprint_id = b.id
		JOIN workspaces w ON wi.workspace_id = w.id
		WHERE wi.status = 'active' AND (wi.workspace_id = ANY($1) OR wi.exposure_policy IN ('org','public'))
		ORDER BY wi.created_at DESC
	`, userWorkspaceIDs)
	if err != nil {
		return nil, fmt.Errorf("list catalog interfaces: %w", err)
	}
	defer rows.Close()

	var interfaces []*models.WorkspaceInterface
	for rows.Next() {
		iface := &models.WorkspaceInterface{}
		if err := rows.Scan(
			&iface.ID, &iface.WorkspaceID, &iface.BlueprintVersionID, &iface.Slug, &iface.Name, &iface.Description,
			&iface.Status, &iface.InvocationMode, &iface.AuthPolicy, &iface.ExposurePolicy,
			&iface.InputSchema, &iface.OutputSchema, &iface.A2AOverrides, &iface.CreatedAt, &iface.UpdatedAt,
			&iface.BlueprintName, &iface.BlueprintSlug, &iface.VersionString, &iface.WorkspaceName,
		); err != nil {
			return nil, fmt.Errorf("scan interface: %w", err)
		}
		interfaces = append(interfaces, iface)
	}
	return interfaces, rows.Err()
}

func (s *Store) ListPublicInterfaces(ctx context.Context) ([]*models.WorkspaceInterface, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT wi.id, wi.workspace_id, wi.blueprint_version_id, wi.slug, wi.name, wi.description, wi.status, wi.invocation_mode, wi.auth_policy, wi.exposure_policy, wi.input_schema, wi.output_schema, wi.a2a_overrides, wi.created_at, wi.updated_at,
		       b.name AS blueprint_name, b.slug AS blueprint_slug, v.version AS version_string, w.name AS workspace_name
		FROM workspace_interfaces wi
		JOIN agent_blueprint_versions v ON wi.blueprint_version_id = v.id
		JOIN agent_blueprints b ON v.blueprint_id = b.id
		JOIN workspaces w ON wi.workspace_id = w.id
		WHERE wi.status = 'active' AND wi.exposure_policy = 'public'
		ORDER BY wi.created_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list public interfaces: %w", err)
	}
	defer rows.Close()

	var interfaces []*models.WorkspaceInterface
	for rows.Next() {
		iface := &models.WorkspaceInterface{}
		if err := rows.Scan(
			&iface.ID, &iface.WorkspaceID, &iface.BlueprintVersionID, &iface.Slug, &iface.Name, &iface.Description,
			&iface.Status, &iface.InvocationMode, &iface.AuthPolicy, &iface.ExposurePolicy,
			&iface.InputSchema, &iface.OutputSchema, &iface.A2AOverrides, &iface.CreatedAt, &iface.UpdatedAt,
			&iface.BlueprintName, &iface.BlueprintSlug, &iface.VersionString, &iface.WorkspaceName,
		); err != nil {
			return nil, fmt.Errorf("scan interface: %w", err)
		}
		interfaces = append(interfaces, iface)
	}
	return interfaces, rows.Err()
}

func (s *Store) listOrgAndPublicInterfaces(ctx context.Context) ([]*models.WorkspaceInterface, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT wi.id, wi.workspace_id, wi.blueprint_version_id, wi.slug, wi.name, wi.description, wi.status, wi.invocation_mode, wi.auth_policy, wi.exposure_policy, wi.input_schema, wi.output_schema, wi.a2a_overrides, wi.created_at, wi.updated_at,
		       b.name AS blueprint_name, b.slug AS blueprint_slug, v.version AS version_string, w.name AS workspace_name
		FROM workspace_interfaces wi
		JOIN agent_blueprint_versions v ON wi.blueprint_version_id = v.id
		JOIN agent_blueprints b ON v.blueprint_id = b.id
		JOIN workspaces w ON wi.workspace_id = w.id
		WHERE wi.status = 'active' AND wi.exposure_policy IN ('org','public')
		ORDER BY wi.created_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list org and public interfaces: %w", err)
	}
	defer rows.Close()

	var interfaces []*models.WorkspaceInterface
	for rows.Next() {
		iface := &models.WorkspaceInterface{}
		if err := rows.Scan(
			&iface.ID, &iface.WorkspaceID, &iface.BlueprintVersionID, &iface.Slug, &iface.Name, &iface.Description,
			&iface.Status, &iface.InvocationMode, &iface.AuthPolicy, &iface.ExposurePolicy,
			&iface.InputSchema, &iface.OutputSchema, &iface.A2AOverrides, &iface.CreatedAt, &iface.UpdatedAt,
			&iface.BlueprintName, &iface.BlueprintSlug, &iface.VersionString, &iface.WorkspaceName,
		); err != nil {
			return nil, fmt.Errorf("scan interface: %w", err)
		}
		interfaces = append(interfaces, iface)
	}
	return interfaces, rows.Err()
}
