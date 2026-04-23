package runtime

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/redhat/chatplatform/internal/platform/config"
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

	t.Run("returns Runtime with mode and capabilities", func(t *testing.T) {
		ctx := context.Background()
		cfg := &config.Config{
			Mode: ModeLocal,
			Providers: config.ProvidersConfig{
				Auth:    AuthProviderLocal,
				Authz:   AuthzProviderLocal,
				Session: SessionProviderMemory,
				DB:      DBProviderSQLite,
				RAG:     RAGProviderDisabled,
			},
			SQLitePath: ":memory:",
		}

		rt, err := Bootstrap(ctx, cfg)
		require.NoError(t, err)
		assert.NotNil(t, rt)
		assert.Equal(t, ModeLocal, rt.Mode)
		assert.Equal(t, ModeLocal, rt.Health.Mode)
		assert.True(t, rt.Capabilities.Conversations)
		assert.False(t, rt.Capabilities.Collaboration)
	})
}
