//go:build integration

package db

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPoolIntegration(t *testing.T) {
	connStr := buildTestConnString()

	pool, err := NewPool(context.Background(), connStr)
	require.NoError(t, err, "should connect to test database on berstuk")
	defer pool.Close()

	// Verify we can execute a query
	var result int
	err = pool.QueryRow(context.Background(), "SELECT 1").Scan(&result)
	require.NoError(t, err)
	assert.Equal(t, 1, result)
}

func TestHealthCheckIntegration(t *testing.T) {
	connStr := buildTestConnString()

	pool, err := NewPool(context.Background(), connStr)
	require.NoError(t, err)
	defer pool.Close()

	err = pool.HealthCheck(context.Background())
	assert.NoError(t, err, "health check should pass for connected pool")
}

func buildTestConnString() string {
	return ConnString(
		getEnvOrDefault("CHATPLATFORM_DB_HOST", "berstuk"),
		getEnvOrDefault("CHATPLATFORM_DB_PORT", "5432"),
		getEnvOrDefault("CHATPLATFORM_DB_NAME", "chatplatform"),
		getEnvOrDefault("CHATPLATFORM_DB_USER", "chatplatform"),
		getEnvOrDefault("CHATPLATFORM_DB_PASSWORD", "devpassword"),
		getEnvOrDefault("CHATPLATFORM_DB_SSLMODE", "disable"),
	)
}

func getEnvOrDefault(key, defaultValue string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultValue
}
