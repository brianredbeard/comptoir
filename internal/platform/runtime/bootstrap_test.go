package runtime

import (
	"context"
	"testing"

	"github.com/redhat/chatplatform/internal/platform/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBootstrap(t *testing.T) {
	t.Run("validates config before bootstrap", func(t *testing.T) {
		ctx := context.Background()
		cfg := &config.Config{
			Mode: "invalid",
		}

		_, err := Bootstrap(ctx, cfg)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid mode")
	})

	t.Run("propagates db init failure for unknown db provider", func(t *testing.T) {
		// Valid mode gets past validation, so Bootstrap proceeds to initDB,
		// which rejects an unknown provider before any real connection attempt.
		ctx := context.Background()
		cfg := &config.Config{
			Mode: ModeStandard,
			Providers: config.ProvidersConfig{
				DB: "mystery",
			},
		}

		rt, err := Bootstrap(ctx, cfg)
		require.Error(t, err)
		assert.Nil(t, rt)
		assert.Contains(t, err.Error(), "unknown db provider")
	})
}

func TestInitDB(t *testing.T) {
	t.Run("rejects unknown provider", func(t *testing.T) {
		cfg := &config.Config{Providers: config.ProvidersConfig{DB: "sqlite"}}
		rt := &Runtime{}

		err := initDB(context.Background(), cfg, rt)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown db provider")
		assert.Nil(t, rt.DB.Pool)
	})
}

func TestInitSessionStore(t *testing.T) {
	t.Run("rejects unknown provider", func(t *testing.T) {
		cfg := &config.Config{Providers: config.ProvidersConfig{Session: "redis"}}
		rt := &Runtime{}

		err := initSessionStore(context.Background(), cfg, rt)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown session provider")
		assert.Nil(t, rt.SessionStore)
	})

	t.Run("postgres session requires a postgres database", func(t *testing.T) {
		// DB.Pool is nil (initDB never ran or failed), so the postgres session
		// store cannot be constructed.
		cfg := &config.Config{Providers: config.ProvidersConfig{Session: SessionProviderPostgres}}
		rt := &Runtime{}

		err := initSessionStore(context.Background(), cfg, rt)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "requires postgres database")
		assert.Nil(t, rt.SessionStore)
	})
}

func TestInitAuthProvider(t *testing.T) {
	t.Run("rejects unknown provider", func(t *testing.T) {
		cfg := &config.Config{Providers: config.ProvidersConfig{Auth: "saml"}}
		rt := &Runtime{}

		err := initAuthProvider(context.Background(), cfg, rt)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown auth provider")
		assert.Nil(t, rt.AuthProvider)
	})
}

func TestInitAuthzChecker(t *testing.T) {
	t.Run("rejects unknown provider", func(t *testing.T) {
		cfg := &config.Config{Providers: config.ProvidersConfig{Authz: "opa"}}
		rt := &Runtime{}

		err := initAuthzChecker(context.Background(), cfg, rt)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown authz provider")
		assert.Nil(t, rt.AuthzChecker)
	})
}
