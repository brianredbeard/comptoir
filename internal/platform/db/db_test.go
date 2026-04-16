package db

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewPool(t *testing.T) {
	connStr := "postgres://user:pass@localhost:5432/testdb?sslmode=disable"

	pool, err := NewPool(context.Background(), connStr)
	require.Error(t, err, "should fail to connect to non-existent database")
	assert.Nil(t, pool)
}

func TestHealthCheck(t *testing.T) {
	// This test requires a real PostgreSQL connection
	// It will be tested in integration tests
	t.Skip("Integration test only")
}
