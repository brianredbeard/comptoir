package runtime

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsValidMode(t *testing.T) {
	t.Run("accepts local", func(t *testing.T) {
		assert.True(t, IsValidMode("local"))
	})

	t.Run("accepts standard", func(t *testing.T) {
		assert.True(t, IsValidMode("standard"))
	})

	t.Run("accepts scaled", func(t *testing.T) {
		assert.True(t, IsValidMode("scaled"))
	})

	t.Run("rejects invalid mode", func(t *testing.T) {
		assert.False(t, IsValidMode("invalid"))
		assert.False(t, IsValidMode(""))
		assert.False(t, IsValidMode("LOCAL"))
	})
}

func TestModeConstants(t *testing.T) {
	assert.Equal(t, "local", ModeLocal)
	assert.Equal(t, "standard", ModeStandard)
	assert.Equal(t, "scaled", ModeScaled)
}

func TestProviderConstants(t *testing.T) {
	// Auth providers
	assert.Equal(t, "local", AuthProviderLocal)
	assert.Equal(t, "oidc", AuthProviderOIDC)

	// Authz providers
	assert.Equal(t, "local", AuthzProviderLocal)
	assert.Equal(t, "spicedb", AuthzProviderSpiceDB)

	// Session providers
	assert.Equal(t, "memory", SessionProviderMemory)
	assert.Equal(t, "postgres", SessionProviderPostgres)

	// DB providers
	assert.Equal(t, "sqlite", DBProviderSQLite)
	assert.Equal(t, "postgres", DBProviderPostgres)

	// RAG providers
	assert.Equal(t, "disabled", RAGProviderDisabled)
	assert.Equal(t, "sidecar", RAGProviderSidecar)
}
