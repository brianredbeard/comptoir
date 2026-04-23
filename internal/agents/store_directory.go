package agents

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redhat/chatplatform/pkg/models"
)

// ListDirectoryEntries queries published blueprints with aggregated metadata for the directory
func (s *Store) ListDirectoryEntries(ctx context.Context, query string, visibility string, workspaceID *uuid.UUID) ([]*models.DirectoryEntry, error) {
	sqlQuery := `
		SELECT
			b.id AS blueprint_id,
			b.workspace_id,
			b.slug,
			b.name,
			b.description,
			b.visibility,
			b.current_version_id,
			v.version AS latest_version,
			v.manifest,
			v.published_at,
			w.name AS workspace_name,
			(SELECT COUNT(*) FROM workspace_interfaces WHERE blueprint_version_id = b.current_version_id) AS interface_count,
			(SELECT COUNT(*) FROM agent_installs WHERE blueprint_id = b.id) AS install_count
		FROM agent_blueprints b
		LEFT JOIN agent_blueprint_versions v ON b.current_version_id = v.id
		LEFT JOIN workspaces w ON b.workspace_id = w.id
		WHERE b.status = 'published'
	`
	args := []interface{}{}
	argIdx := 1

	// Exclude private blueprints from directory
	sqlQuery += " AND b.visibility != 'private'"

	// Optional text search
	if query != "" {
		sqlQuery += fmt.Sprintf(" AND (b.name ILIKE $%d OR b.description ILIKE $%d)", argIdx, argIdx)
		args = append(args, "%"+query+"%")
		argIdx++
	}

	// Optional visibility filter
	if visibility != "" {
		sqlQuery += fmt.Sprintf(" AND b.visibility = $%d", argIdx)
		args = append(args, visibility)
		argIdx++
	}

	// Optional workspace filter
	if workspaceID != nil {
		sqlQuery += fmt.Sprintf(" AND b.workspace_id = $%d", argIdx)
		args = append(args, *workspaceID)
	}

	sqlQuery += " ORDER BY v.published_at DESC"

	rows, err := s.pool.Query(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("query directory entries: %w", err)
	}
	defer rows.Close()

	var entries []*models.DirectoryEntry
	for rows.Next() {
		var entry models.DirectoryEntry
		err := rows.Scan(
			&entry.BlueprintID,
			&entry.WorkspaceID,
			&entry.Slug,
			&entry.Name,
			&entry.Description,
			&entry.Visibility,
			&entry.CurrentVersionID,
			&entry.LatestVersion,
			&entry.Manifest,
			&entry.PublishedAt,
			&entry.WorkspaceName,
			&entry.InterfaceCount,
			&entry.InstallCount,
		)
		if err != nil {
			return nil, fmt.Errorf("scan directory entry: %w", err)
		}
		entries = append(entries, &entry)
	}

	return entries, rows.Err()
}

// GetDirectoryEntry retrieves a single directory entry by blueprint ID
func (s *Store) GetDirectoryEntry(ctx context.Context, blueprintID uuid.UUID) (*models.DirectoryEntry, error) {
	var entry models.DirectoryEntry
	err := s.pool.QueryRow(ctx, `
		SELECT
			b.id AS blueprint_id,
			b.workspace_id,
			b.slug,
			b.name,
			b.description,
			b.visibility,
			b.current_version_id,
			v.version AS latest_version,
			v.manifest,
			v.published_at,
			w.name AS workspace_name,
			(SELECT COUNT(*) FROM workspace_interfaces WHERE blueprint_version_id = b.current_version_id) AS interface_count,
			(SELECT COUNT(*) FROM agent_installs WHERE blueprint_id = b.id) AS install_count
		FROM agent_blueprints b
		LEFT JOIN agent_blueprint_versions v ON b.current_version_id = v.id
		LEFT JOIN workspaces w ON b.workspace_id = w.id
		WHERE b.id = $1 AND b.status = 'published' AND b.visibility != 'private'
	`, blueprintID).Scan(
		&entry.BlueprintID,
		&entry.WorkspaceID,
		&entry.Slug,
		&entry.Name,
		&entry.Description,
		&entry.Visibility,
		&entry.CurrentVersionID,
		&entry.LatestVersion,
		&entry.Manifest,
		&entry.PublishedAt,
		&entry.WorkspaceName,
		&entry.InterfaceCount,
		&entry.InstallCount,
	)

	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get directory entry: %w", err)
	}

	return &entry, nil
}
