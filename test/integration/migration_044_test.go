//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// TestMigration044_NullableCreatorColumns verifies that INSERT with NULL created_by/owner_id
// succeeds for all tables affected by migration 000044 (service-account support).
func TestMigration044_NullableCreatorColumns(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, cfg.dbConnString())
	require.NoError(t, err, "failed to connect to PostgreSQL")
	defer conn.Close(ctx)

	t.Run("workspaces accepts NULL owner_id", func(t *testing.T) {
		tx, err := conn.Begin(ctx)
		require.NoError(t, err)
		defer tx.Rollback(ctx)

		var wsID string
		err = tx.QueryRow(ctx, `
			INSERT INTO workspaces (name, description, owner_id)
			VALUES ($1, $2, $3)
			RETURNING id
		`, "Service Account Workspace", "Created by service account", nil).Scan(&wsID)
		require.NoError(t, err, "INSERT with NULL owner_id should succeed")
	})

	t.Run("agent_blueprints accepts NULL created_by", func(t *testing.T) {
		tx, err := conn.Begin(ctx)
		require.NoError(t, err)
		defer tx.Rollback(ctx)

		var wsID string
		err = tx.QueryRow(ctx, `INSERT INTO workspaces (name, owner_id) VALUES ($1, $2) RETURNING id`,
			"WS for Blueprint", nil).Scan(&wsID)
		require.NoError(t, err)

		var bpID string
		err = tx.QueryRow(ctx, `
			INSERT INTO agent_blueprints (workspace_id, slug, name, description, status, visibility, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id
		`, wsID, "test-blueprint", "Test Blueprint", "Description", "draft", "private", nil).Scan(&bpID)
		require.NoError(t, err, "INSERT with NULL created_by should succeed")
	})

	t.Run("agent_blueprint_versions accepts NULL created_by", func(t *testing.T) {
		tx, err := conn.Begin(ctx)
		require.NoError(t, err)
		defer tx.Rollback(ctx)

		// Need a workspace + blueprint first
		var wsID string
		err = tx.QueryRow(ctx, `INSERT INTO workspaces (name, owner_id) VALUES ($1, $2) RETURNING id`,
			"WS for Version", nil).Scan(&wsID)
		require.NoError(t, err)

		var bpID string
		err = tx.QueryRow(ctx, `
			INSERT INTO agent_blueprints (workspace_id, slug, name, description, status, visibility, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id
		`, wsID, "blueprint-for-version", "Blueprint for Version", "", "draft", "private", nil).Scan(&bpID)
		require.NoError(t, err)

		var versionID string
		err = tx.QueryRow(ctx, `
			INSERT INTO agent_blueprint_versions (blueprint_id, version, manifest, created_by)
			VALUES ($1, $2, $3, $4)
			RETURNING id
		`, bpID, "1.0.0", `{"name":"test"}`, nil).Scan(&versionID)
		require.NoError(t, err, "INSERT with NULL created_by should succeed")
	})

	t.Run("agent_installs accepts NULL created_by", func(t *testing.T) {
		tx, err := conn.Begin(ctx)
		require.NoError(t, err)
		defer tx.Rollback(ctx)

		// Need workspace, blueprint, and version first
		var wsID, bpID, versionID string
		err = tx.QueryRow(ctx, `
			INSERT INTO workspaces (name, owner_id) VALUES ($1, $2) RETURNING id
		`, "Workspace for Install", nil).Scan(&wsID)
		require.NoError(t, err)

		err = tx.QueryRow(ctx, `
			INSERT INTO agent_blueprints (workspace_id, slug, name, status, visibility, created_by) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id
		`, wsID, "bp", "BP", "published", "private", nil).Scan(&bpID)
		require.NoError(t, err)

		err = tx.QueryRow(ctx, `
			INSERT INTO agent_blueprint_versions (blueprint_id, version, manifest, created_by) VALUES ($1, $2, $3, $4) RETURNING id
		`, bpID, "1.0.0", `{}`, nil).Scan(&versionID)
		require.NoError(t, err)

		var installID string
		err = tx.QueryRow(ctx, `
			INSERT INTO agent_installs (workspace_id, blueprint_id, blueprint_version_id, display_name, status, update_channel, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id
		`, wsID, bpID, versionID, "Test Install", "active", "auto_minor", nil).Scan(&installID)
		require.NoError(t, err, "INSERT with NULL created_by should succeed")
	})

	t.Run("agent_schedules accepts NULL created_by", func(t *testing.T) {
		tx, err := conn.Begin(ctx)
		require.NoError(t, err)
		defer tx.Rollback(ctx)

		// Need workspace and install first
		var wsID, bpID, versionID, installID string
		err = tx.QueryRow(ctx, `
			INSERT INTO workspaces (name, owner_id) VALUES ($1, $2) RETURNING id
		`, "Workspace for Schedule", nil).Scan(&wsID)
		require.NoError(t, err)

		err = tx.QueryRow(ctx, `
			INSERT INTO agent_blueprints (workspace_id, slug, name, status, visibility, created_by) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id
		`, wsID, "bp", "BP", "published", "private", nil).Scan(&bpID)
		require.NoError(t, err)

		err = tx.QueryRow(ctx, `
			INSERT INTO agent_blueprint_versions (blueprint_id, version, manifest, created_by) VALUES ($1, $2, $3, $4) RETURNING id
		`, bpID, "1.0.0", `{}`, nil).Scan(&versionID)
		require.NoError(t, err)

		err = tx.QueryRow(ctx, `
			INSERT INTO agent_installs (workspace_id, blueprint_id, blueprint_version_id, display_name, status, update_channel, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id
		`, wsID, bpID, versionID, "Install for Schedule", "active", "auto_minor", nil).Scan(&installID)
		require.NoError(t, err)

		var scheduleID string
		err = tx.QueryRow(ctx, `
			INSERT INTO agent_schedules (workspace_id, install_id, name, cron_expr, enabled, created_by)
			VALUES ($1, $2, $3, $4, $5, $6)
			RETURNING id
		`, wsID, installID, "test-schedule", "0 0 * * *", true, nil).Scan(&scheduleID)
		require.NoError(t, err, "INSERT with NULL created_by should succeed")
	})
}
