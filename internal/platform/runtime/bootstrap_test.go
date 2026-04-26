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
}
