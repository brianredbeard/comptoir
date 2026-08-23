//go:build integration

package integration

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/stretchr/testify/require"
)

// TestGatewayKeyScopes_RoundTrip verifies the real pgx text[] <-> []string path:
// a gateway_keys row with scopes is validated through the store and returns those
// scopes. Guards against a driver-level scan mismatch that unit tests (pgxmock)
// can't catch, and confirms the 000052 migration column works end to end.
func TestGatewayKeyScopes_RoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool := requireDB(t, ctx)
	defer pool.Close()

	// Fixtures: an owner user and a workspace (gateway_keys FKs both).
	ownerID := uuid.New()
	_, err := pool.Exec(ctx, `INSERT INTO users (id, keycloak_sub, email) VALUES ($1, $2, $3)`,
		ownerID, "itest|gk-scopes-"+ownerID.String(), ownerID.String()+"@example.com")
	require.NoError(t, err, "create owner user")

	var wsID uuid.UUID
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO workspaces (name, owner_id) VALUES ($1, $2) RETURNING id`,
		"gk-scopes-itest-"+uuid.NewString(), ownerID).Scan(&wsID))

	secret := []byte("itest-hmac-secret")
	plaintext := "gk_itest_" + uuid.NewString()
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(plaintext))
	hash := mac.Sum(nil)

	keyID := uuid.New()
	_, err = pool.Exec(ctx, `
		INSERT INTO gateway_keys (id, workspace_id, name, description, hmac_hash, vault_path, owner_user_id, enabled, scopes)
		VALUES ($1, $2, $3, $4, $5, $6, $7, true, $8)`,
		keyID, wsID, "itest-key", "", hash, "x", ownerID, []string{"chat:read", "chat:write"})
	require.NoError(t, err, "insert gateway key with scopes")

	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM gateway_keys WHERE id = $1`, keyID)
		_, _ = pool.Exec(bg, `DELETE FROM workspaces WHERE id = $1`, wsID)
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = $1`, ownerID)
	})

	store := auth.NewGatewayKeyStore(pool, nil, secret)
	gk, err := store.ValidateKey(ctx, plaintext)
	require.NoError(t, err, "ValidateKey should find and scan the key (incl. scopes)")
	require.Equal(t, keyID, gk.ID)
	require.Equal(t, wsID, gk.WorkspaceID)
	require.Equal(t, []string{"chat:read", "chat:write"}, gk.Scopes, "scopes must round-trip through pgx")
}
