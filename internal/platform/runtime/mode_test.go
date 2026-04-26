package runtime

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsValidMode(t *testing.T) {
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
		assert.False(t, IsValidMode("local"))
	})
}

func TestModeConstants(t *testing.T) {
	assert.Equal(t, "standard", ModeStandard)
	assert.Equal(t, "scaled", ModeScaled)
}

func TestProviderConstants(t *testing.T) {
	// Auth providers
	assert.Equal(t, "oidc", AuthProviderOIDC)

	// Authz providers
	assert.Equal(t, "spicedb", AuthzProviderSpiceDB)

	// Session providers
	assert.Equal(t, "postgres", SessionProviderPostgres)

	// DB providers
	assert.Equal(t, "postgres", DBProviderPostgres)

	// RAG providers
	assert.Equal(t, "disabled", RAGProviderDisabled)
	assert.Equal(t, "sidecar", RAGProviderSidecar)
}
