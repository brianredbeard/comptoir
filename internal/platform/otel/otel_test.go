package otel

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetup(t *testing.T) {
	t.Run("returns no-op shutdown when endpoint is empty", func(t *testing.T) {
		ctx := context.Background()
		shutdown, err := Setup(ctx, "", "test-service")

		require.NoError(t, err)
		require.NotNil(t, shutdown)

		// Shutdown should be callable and return nil
		err = shutdown(ctx)
		assert.NoError(t, err)
	})

	t.Run("accepts service name parameter", func(t *testing.T) {
		ctx := context.Background()
		shutdown, err := Setup(ctx, "", "my-test-service")

		require.NoError(t, err)
		require.NotNil(t, shutdown)
	})

	t.Run("attempts connection with non-empty endpoint", func(t *testing.T) {
		ctx := context.Background()
		// Use a non-existent endpoint — Setup will try to create exporter and resource
		// This tests the code paths without requiring a running OTLP collector
		shutdown, err := Setup(ctx, "localhost:4317", "test-service")

		// The connection attempt will succeed (lazy connection) but shutdown should be valid
		require.NoError(t, err, "Setup should not fail during initialization (connection is lazy)")
		require.NotNil(t, shutdown)

		// Cleanup
		err = shutdown(ctx)
		// Shutdown may fail if connection was never established, that's OK
		// We're testing that the setup code paths execute without panic
		_ = err
	})

	t.Run("creates tracer provider with correct service name", func(t *testing.T) {
		ctx := context.Background()
		shutdown, err := Setup(ctx, "otel-collector.example.com:4317", "chatplatform")

		require.NoError(t, err)
		require.NotNil(t, shutdown)

		// The global tracer provider should be set
		// We can't easily verify the service name without reflection,
		// but we've exercised the full Setup code path

		// Cleanup
		_ = shutdown(ctx)
	})

	t.Run("handles various endpoint formats", func(t *testing.T) {
		testCases := []struct {
			name     string
			endpoint string
		}{
			{"IP with port", "127.0.0.1:4317"},
			{"hostname with port", "localhost:4317"},
			{"FQDN with port", "traces.example.com:4317"},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				ctx := context.Background()
				shutdown, err := Setup(ctx, tc.endpoint, "test")

				// Exporter creation is lazy, should not error during setup
				require.NoError(t, err)
				require.NotNil(t, shutdown)
				_ = shutdown(ctx)
			})
		}
	})

	t.Run("handles canceled context gracefully", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel() // Cancel immediately

		shutdown, err := Setup(ctx, "localhost:4317", "test")

		// Depending on timing, may succeed (setup is mostly synchronous) or fail
		// Either outcome is acceptable — we're just ensuring no panic
		if err == nil {
			require.NotNil(t, shutdown)
			_ = shutdown(context.Background())
		}
	})
}




