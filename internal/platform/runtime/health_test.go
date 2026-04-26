package runtime

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/redhat/chatplatform/internal/platform/config"
)

func TestHealthReport(t *testing.T) {
	t.Run("STANDARD mode health includes all enterprise providers", func(t *testing.T) {
		report := NewHealthReport(ModeStandard, config.ProvidersConfig{
			Auth:    AuthProviderOIDC,
			Authz:   AuthzProviderSpiceDB,
			Session: SessionProviderPostgres,
			DB:      DBProviderPostgres,
			RAG:     RAGProviderSidecar,
		})

		assert.Equal(t, ModeStandard, report.Mode)
		assert.Equal(t, AuthProviderOIDC, report.Providers.Auth)
		assert.Equal(t, AuthzProviderSpiceDB, report.Providers.Authz)
		assert.Equal(t, SessionProviderPostgres, report.Providers.Session)
		assert.Equal(t, DBProviderPostgres, report.Providers.DB)
		assert.Equal(t, RAGProviderSidecar, report.Providers.RAG)
	})

	t.Run("health report includes capabilities", func(t *testing.T) {
		report := NewHealthReport(ModeStandard, config.ProvidersConfig{})

		caps := report.Capabilities
		assert.True(t, caps.Conversations)
		assert.True(t, caps.Collaboration)
	})
}
