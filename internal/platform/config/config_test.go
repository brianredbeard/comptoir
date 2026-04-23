package config

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadFromEnv(t *testing.T) {
	// Set env vars
	os.Setenv("CHATPLATFORM_DB_HOST", "testhost")
	os.Setenv("CHATPLATFORM_DB_PORT", "5433")
	os.Setenv("CHATPLATFORM_DB_NAME", "testdb")
	os.Setenv("CHATPLATFORM_DB_USER", "testuser")
	os.Setenv("CHATPLATFORM_DB_PASSWORD", "testpass")
	os.Setenv("CHATPLATFORM_DB_SSLMODE", "require")
	os.Setenv("CHATPLATFORM_KEYCLOAK_URL", "http://keycloak:8080")
	os.Setenv("CHATPLATFORM_KEYCLOAK_REALM", "testrealm")
	os.Setenv("CHATPLATFORM_KEYCLOAK_CLIENT_ID", "testclient")
	os.Setenv("CHATPLATFORM_KEYCLOAK_CLIENT_SECRET", "testsecret")
	os.Setenv("CHATPLATFORM_LISTEN_ADDR", ":9090")
	defer func() {
		os.Unsetenv("CHATPLATFORM_DB_HOST")
		os.Unsetenv("CHATPLATFORM_DB_PORT")
		os.Unsetenv("CHATPLATFORM_DB_NAME")
		os.Unsetenv("CHATPLATFORM_DB_USER")
		os.Unsetenv("CHATPLATFORM_DB_PASSWORD")
		os.Unsetenv("CHATPLATFORM_DB_SSLMODE")
		os.Unsetenv("CHATPLATFORM_KEYCLOAK_URL")
		os.Unsetenv("CHATPLATFORM_KEYCLOAK_REALM")
		os.Unsetenv("CHATPLATFORM_KEYCLOAK_CLIENT_ID")
		os.Unsetenv("CHATPLATFORM_KEYCLOAK_CLIENT_SECRET")
		os.Unsetenv("CHATPLATFORM_LISTEN_ADDR")
	}()

	cfg, err := Load()
	require.NoError(t, err)

	assert.Equal(t, "testhost", cfg.DB.Host)
	assert.Equal(t, 5433, cfg.DB.Port)
	assert.Equal(t, "testdb", cfg.DB.Name)
	assert.Equal(t, "testuser", cfg.DB.User)
	assert.Equal(t, "testpass", cfg.DB.Password)
	assert.Equal(t, "require", cfg.DB.SSLMode)
	assert.Equal(t, "http://keycloak:8080", cfg.Keycloak.URL)
	assert.Equal(t, "testrealm", cfg.Keycloak.Realm)
	assert.Equal(t, "testclient", cfg.Keycloak.ClientID)
	assert.Equal(t, "testsecret", cfg.Keycloak.ClientSecret)
	assert.Equal(t, ":9090", cfg.ListenAddr)
}

func TestLoadDefaults(t *testing.T) {
	// Clear all relevant env vars
	os.Clearenv()

	cfg, err := Load()
	require.NoError(t, err)

	// Should have reasonable defaults
	assert.NotEmpty(t, cfg.DB.Host)
	assert.NotZero(t, cfg.DB.Port)
	assert.NotEmpty(t, cfg.ListenAddr)
}

func TestUploadConfig(t *testing.T) {
	t.Run("loads from env var", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_UPLOAD_DIR", "/custom/uploads")
		defer os.Unsetenv("CHATPLATFORM_UPLOAD_DIR")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "/custom/uploads", cfg.Upload.Dir)
	})

	t.Run("defaults to data/uploads/", func(t *testing.T) {
		os.Clearenv()

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "data/uploads/", cfg.Upload.Dir)
	})
}

func TestRuntimeMode(t *testing.T) {
	t.Run("defaults to STANDARD when not set", func(t *testing.T) {
		os.Clearenv()

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "standard", cfg.Mode)
	})

	t.Run("loads LOCAL mode from env", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_MODE", "local")
		defer os.Unsetenv("CHATPLATFORM_MODE")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "local", cfg.Mode)
	})

	t.Run("loads STANDARD mode from env", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_MODE", "standard")
		defer os.Unsetenv("CHATPLATFORM_MODE")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "standard", cfg.Mode)
	})

	t.Run("loads SCALED mode from env", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_MODE", "scaled")
		defer os.Unsetenv("CHATPLATFORM_MODE")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "scaled", cfg.Mode)
	})

	t.Run("rejects invalid mode", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_MODE", "invalid")
		defer os.Unsetenv("CHATPLATFORM_MODE")

		_, err := Load()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid mode")
	})
}

func TestProviderConfig(t *testing.T) {
	t.Run("loads provider overrides", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_AUTH_PROVIDER", "local")
		os.Setenv("CHATPLATFORM_AUTHZ_PROVIDER", "local")
		os.Setenv("CHATPLATFORM_SESSION_PROVIDER", "memory")
		os.Setenv("CHATPLATFORM_DB_PROVIDER", "sqlite")
		os.Setenv("CHATPLATFORM_RAG_PROVIDER", "disabled")
		defer func() {
			os.Unsetenv("CHATPLATFORM_AUTH_PROVIDER")
			os.Unsetenv("CHATPLATFORM_AUTHZ_PROVIDER")
			os.Unsetenv("CHATPLATFORM_SESSION_PROVIDER")
			os.Unsetenv("CHATPLATFORM_DB_PROVIDER")
			os.Unsetenv("CHATPLATFORM_RAG_PROVIDER")
		}()

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "local", cfg.Providers.Auth)
		assert.Equal(t, "local", cfg.Providers.Authz)
		assert.Equal(t, "memory", cfg.Providers.Session)
		assert.Equal(t, "sqlite", cfg.Providers.DB)
		assert.Equal(t, "disabled", cfg.Providers.RAG)
	})

	t.Run("defaults providers based on STANDARD mode", func(t *testing.T) {
		os.Clearenv()

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "oidc", cfg.Providers.Auth)
		assert.Equal(t, "spicedb", cfg.Providers.Authz)
		assert.Equal(t, "postgres", cfg.Providers.Session)
		assert.Equal(t, "postgres", cfg.Providers.DB)
		assert.Equal(t, "sidecar", cfg.Providers.RAG)
	})

	t.Run("defaults providers for LOCAL mode", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_MODE", "local")
		defer os.Unsetenv("CHATPLATFORM_MODE")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "local", cfg.Providers.Auth)
		assert.Equal(t, "local", cfg.Providers.Authz)
		assert.Equal(t, "memory", cfg.Providers.Session)
		assert.Equal(t, "sqlite", cfg.Providers.DB)
		assert.Equal(t, "disabled", cfg.Providers.RAG)
	})
}

func TestExternalURL(t *testing.T) {
	t.Run("loads from env", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_EXTERNAL_URL", "https://chat.example.com")
		defer os.Unsetenv("CHATPLATFORM_EXTERNAL_URL")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "https://chat.example.com", cfg.ExternalURL)
	})

	t.Run("defaults to empty for local development", func(t *testing.T) {
		os.Clearenv()

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "", cfg.ExternalURL)
	})
}

func TestSQLitePath(t *testing.T) {
	t.Run("loads from env", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_SQLITE_PATH", "/custom/db.sqlite")
		defer os.Unsetenv("CHATPLATFORM_SQLITE_PATH")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "/custom/db.sqlite", cfg.SQLitePath)
	})

	t.Run("defaults to data/chatplatform.db", func(t *testing.T) {
		os.Clearenv()

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "data/chatplatform.db", cfg.SQLitePath)
	})
}
