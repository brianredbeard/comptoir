//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPostgresConnection(t *testing.T) {
	requirePostgres(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, cfg.dbConnString())
	require.NoError(t, err, "failed to connect to PostgreSQL at %s:%s", cfg.DBHost, cfg.DBPort)
	defer conn.Close(ctx)

	var result int
	err = conn.QueryRow(ctx, "SELECT 1").Scan(&result)
	require.NoError(t, err)
	assert.Equal(t, 1, result)
}

func TestPgvectorExtensionInstalled(t *testing.T) {
	requirePostgres(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, cfg.dbConnString())
	require.NoError(t, err)
	defer conn.Close(ctx)

	var extName string
	err = conn.QueryRow(ctx,
		"SELECT extname FROM pg_extension WHERE extname = 'vector'",
	).Scan(&extName)
	require.NoError(t, err, "pgvector extension not found — init.sql may not have run")
	assert.Equal(t, "vector", extName)
}

func TestPgvectorOperations(t *testing.T) {
	requirePostgres(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, cfg.dbConnString())
	require.NoError(t, err)
	defer conn.Close(ctx)

	// Create a temporary table with a vector column
	_, err = conn.Exec(ctx, `
		CREATE TEMPORARY TABLE test_vectors (
			id SERIAL PRIMARY KEY,
			embedding vector(3)
		)
	`)
	require.NoError(t, err)

	// Insert test vectors
	_, err = conn.Exec(ctx, `
		INSERT INTO test_vectors (embedding) VALUES
			('[1,0,0]'),
			('[0,1,0]'),
			('[0,0,1]'),
			('[0.9,0.1,0]')
	`)
	require.NoError(t, err)

	// Cosine similarity search: find vectors closest to [1,0,0]
	var id int
	err = conn.QueryRow(ctx, `
		SELECT id FROM test_vectors
		ORDER BY embedding <=> '[1,0,0]'
		LIMIT 1
	`).Scan(&id)
	require.NoError(t, err)
	assert.Equal(t, 1, id, "closest vector to [1,0,0] should be id=1")
}

func TestUUIDExtension(t *testing.T) {
	requirePostgres(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, cfg.dbConnString())
	require.NoError(t, err)
	defer conn.Close(ctx)

	var uuid string
	err = conn.QueryRow(ctx, "SELECT uuid_generate_v4()::text").Scan(&uuid)
	require.NoError(t, err)
	assert.Len(t, uuid, 36, "UUID should be 36 characters (with hyphens)")
}
