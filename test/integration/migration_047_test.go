//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// TestMigration047_CatalogIdentityTables verifies that migration 000047 creates
// model_families, model_aliases with correct constraints, and extends provider_models + token_usage.
func TestMigration047_CatalogIdentityTables(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, cfg.dbConnString())
	require.NoError(t, err, "failed to connect to PostgreSQL")
	defer conn.Close(ctx)

	t.Run("model_families table exists with vendor index", func(t *testing.T) {
		tx, err := conn.Begin(ctx)
		require.NoError(t, err)
		defer tx.Rollback(ctx)

		var familyID string
		err = tx.QueryRow(ctx, `
			INSERT INTO model_families (name, vendor, display_name)
			VALUES ($1, $2, $3)
			RETURNING id
		`, "gpt-4o", "openai", "GPT-4o").Scan(&familyID)
		require.NoError(t, err, "INSERT into model_families should succeed")

		// Verify unique constraint on name
		err = tx.QueryRow(ctx, `
			INSERT INTO model_families (name, vendor, display_name)
			VALUES ($1, $2, $3)
			RETURNING id
		`, "gpt-4o", "anthropic", "GPT-4o Clone").Scan(&familyID)
		require.Error(t, err, "duplicate name should violate UNIQUE constraint")
	})

	t.Run("model_aliases CHECK constraint enforces offering XOR family", func(t *testing.T) {
		tx, err := conn.Begin(ctx)
		require.NoError(t, err)
		defer tx.Rollback(ctx)

		// Create a family and offering for FK references
		var familyID, offeringID string
		err = tx.QueryRow(ctx, `
			INSERT INTO model_families (name, vendor, display_name)
			VALUES ($1, $2, $3) RETURNING id
		`, "test-family", "openai", "Test Family").Scan(&familyID)
		require.NoError(t, err)

		// Need provider first for offering FK
		var providerID string
		err = tx.QueryRow(ctx, `
			INSERT INTO model_providers (name, provider_type, is_enabled)
			VALUES ($1, $2, $3) RETURNING id
		`, "test-provider", "generic", true).Scan(&providerID)
		require.NoError(t, err)

		err = tx.QueryRow(ctx, `
			INSERT INTO provider_models (provider_id, model_id, is_enabled)
			VALUES ($1, $2, $3) RETURNING id
		`, providerID, "test-model", true).Scan(&offeringID)
		require.NoError(t, err)

		// Valid: offering_id set, family_id NULL
		var aliasID string
		err = tx.QueryRow(ctx, `
			INSERT INTO model_aliases (name, offering_id, family_id)
			VALUES ($1, $2, $3) RETURNING id
		`, "alias-to-offering", offeringID, nil).Scan(&aliasID)
		require.NoError(t, err, "offering_id with NULL family_id should succeed")

		// Valid: family_id set, offering_id NULL
		err = tx.QueryRow(ctx, `
			INSERT INTO model_aliases (name, offering_id, family_id)
			VALUES ($1, $2, $3) RETURNING id
		`, "alias-to-family", nil, familyID).Scan(&aliasID)
		require.NoError(t, err, "family_id with NULL offering_id should succeed")

		// Invalid: both set
		err = tx.QueryRow(ctx, `
			INSERT INTO model_aliases (name, offering_id, family_id)
			VALUES ($1, $2, $3) RETURNING id
		`, "alias-both", offeringID, familyID).Scan(&aliasID)
		require.Error(t, err, "both offering_id and family_id should violate CHECK constraint")

		// Invalid: both NULL
		err = tx.QueryRow(ctx, `
			INSERT INTO model_aliases (name, offering_id, family_id)
			VALUES ($1, $2, $3) RETURNING id
		`, "alias-none", nil, nil).Scan(&aliasID)
		require.Error(t, err, "both NULL should violate CHECK constraint")
	})

	t.Run("model_aliases UNIQUE constraint on (name, workspace_id)", func(t *testing.T) {
		tx, err := conn.Begin(ctx)
		require.NoError(t, err)
		defer tx.Rollback(ctx)

		// Create family for FK
		var familyID string
		err = tx.QueryRow(ctx, `
			INSERT INTO model_families (name, vendor, display_name)
			VALUES ($1, $2, $3) RETURNING id
		`, "unique-test-family", "openai", "Unique Test").Scan(&familyID)
		require.NoError(t, err)

		// Global alias (workspace_id NULL)
		var aliasID string
		err = tx.QueryRow(ctx, `
			INSERT INTO model_aliases (name, offering_id, family_id, workspace_id)
			VALUES ($1, $2, $3, $4) RETURNING id
		`, "global-alias", nil, familyID, nil).Scan(&aliasID)
		require.NoError(t, err)

		// Duplicate global alias should fail (partial unique index on name WHERE workspace_id IS NULL)
		err = tx.QueryRow(ctx, `
			INSERT INTO model_aliases (name, offering_id, family_id, workspace_id)
			VALUES ($1, $2, $3, $4) RETURNING id
		`, "global-alias", nil, familyID, nil).Scan(&aliasID)
		require.Error(t, err, "duplicate global alias (name WHERE workspace_id IS NULL) should violate unique index")

		// Workspace-scoped alias (same name, different workspace)
		var wsID string
		err = tx.QueryRow(ctx, `
			INSERT INTO workspaces (name) VALUES ($1) RETURNING id
		`, "Test Workspace").Scan(&wsID)
		require.NoError(t, err)

		err = tx.QueryRow(ctx, `
			INSERT INTO model_aliases (name, offering_id, family_id, workspace_id)
			VALUES ($1, $2, $3, $4) RETURNING id
		`, "global-alias", nil, familyID, wsID).Scan(&aliasID)
		require.NoError(t, err, "same name, different workspace should succeed")
	})

	t.Run("provider_models has model_family_id FK", func(t *testing.T) {
		tx, err := conn.Begin(ctx)
		require.NoError(t, err)
		defer tx.Rollback(ctx)

		// Create family and provider
		var familyID, providerID string
		err = tx.QueryRow(ctx, `
			INSERT INTO model_families (name, vendor, display_name)
			VALUES ($1, $2, $3) RETURNING id
		`, "family-fk-test", "openai", "Family FK Test").Scan(&familyID)
		require.NoError(t, err)

		err = tx.QueryRow(ctx, `
			INSERT INTO model_providers (name, provider_type, is_enabled)
			VALUES ($1, $2, $3) RETURNING id
		`, "provider-fk-test", "generic", true).Scan(&providerID)
		require.NoError(t, err)

		// Insert offering with family_id FK
		var offeringID string
		err = tx.QueryRow(ctx, `
			INSERT INTO provider_models (provider_id, model_id, is_enabled, model_family_id)
			VALUES ($1, $2, $3, $4) RETURNING id
		`, providerID, "test-model-fk", true, familyID).Scan(&offeringID)
		require.NoError(t, err, "provider_models with model_family_id FK should succeed")

		// Verify FK enforced — invalid UUID should fail
		err = tx.QueryRow(ctx, `
			INSERT INTO provider_models (provider_id, model_id, is_enabled, model_family_id)
			VALUES ($1, $2, $3, $4) RETURNING id
		`, providerID, "test-bad-fk", true, "00000000-0000-0000-0000-000000000000").Scan(&offeringID)
		require.Error(t, err, "invalid model_family_id should violate FK constraint")
	})

	t.Run("token_usage has provider_offering_id and model_family_id", func(t *testing.T) {
		tx, err := conn.Begin(ctx)
		require.NoError(t, err)
		defer tx.Rollback(ctx)

		// Set up family, provider, offering, user, workspace, conversation, message
		var familyID, providerID, offeringID, userID, wsID, convID, msgID string

		err = tx.QueryRow(ctx, `
			INSERT INTO model_families (name, vendor, display_name)
			VALUES ($1, $2, $3) RETURNING id
		`, "usage-family", "openai", "Usage Test").Scan(&familyID)
		require.NoError(t, err)

		err = tx.QueryRow(ctx, `
			INSERT INTO users (email, name) VALUES ($1, $2) RETURNING id
		`, "test@example.com", "Test User").Scan(&userID)
		require.NoError(t, err)

		err = tx.QueryRow(ctx, `
			INSERT INTO workspaces (name, owner_id) VALUES ($1, $2) RETURNING id
		`, "Usage WS", userID).Scan(&wsID)
		require.NoError(t, err)

		err = tx.QueryRow(ctx, `
			INSERT INTO conversations (workspace_id, user_id, title)
			VALUES ($1, $2, $3) RETURNING id
		`, wsID, userID, "Test Convo").Scan(&convID)
		require.NoError(t, err)

		err = tx.QueryRow(ctx, `
			INSERT INTO messages (conversation_id, role, content, created_by)
			VALUES ($1, $2, $3, $4) RETURNING id
		`, convID, "user", "test", userID).Scan(&msgID)
		require.NoError(t, err)

		err = tx.QueryRow(ctx, `
			INSERT INTO model_providers (name, provider_type, is_enabled)
			VALUES ($1, $2, $3) RETURNING id
		`, "usage-provider", "generic", true).Scan(&providerID)
		require.NoError(t, err)

		err = tx.QueryRow(ctx, `
			INSERT INTO provider_models (provider_id, model_id, is_enabled, model_family_id)
			VALUES ($1, $2, $3, $4) RETURNING id
		`, providerID, "usage-model", true, familyID).Scan(&offeringID)
		require.NoError(t, err)

		// Insert usage with both new UUID columns
		err = tx.QueryRow(ctx, `
			INSERT INTO token_usage (
				user_id, workspace_id, provider_id, model_id,
				conversation_id, message_id,
				input_tokens, output_tokens,
				provider_offering_id, model_family_id
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			RETURNING id
		`, userID, wsID, providerID, "test-model", convID, msgID, 10, 20, offeringID, familyID).Scan(&msgID)
		require.NoError(t, err, "token_usage with offering/family IDs should succeed")
	})
}
