package config

import (
	"os"
	"strings"
	"testing"
	"time"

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

func TestWorkspaceEnforcementMode(t *testing.T) {
	t.Run("defaults to enforce", func(t *testing.T) {
		os.Clearenv()

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "enforce", cfg.WorkspaceEnforcementMode)
	})

	t.Run("loads log from env", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_WORKSPACE_ENFORCEMENT", "log")
		defer os.Unsetenv("CHATPLATFORM_WORKSPACE_ENFORCEMENT")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "log", cfg.WorkspaceEnforcementMode)
	})

	t.Run("loads warn from env", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_WORKSPACE_ENFORCEMENT", "warn")
		defer os.Unsetenv("CHATPLATFORM_WORKSPACE_ENFORCEMENT")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "warn", cfg.WorkspaceEnforcementMode)
	})

	t.Run("loads enforce from env", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_WORKSPACE_ENFORCEMENT", "enforce")
		defer os.Unsetenv("CHATPLATFORM_WORKSPACE_ENFORCEMENT")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "enforce", cfg.WorkspaceEnforcementMode)
	})

	t.Run("rejects invalid mode", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_WORKSPACE_ENFORCEMENT", "invalid")
		defer os.Unsetenv("CHATPLATFORM_WORKSPACE_ENFORCEMENT")

		_, err := Load()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid workspace enforcement mode")
		assert.Contains(t, err.Error(), "invalid")
	})
}

func TestToolEnforcementMode(t *testing.T) {
	t.Run("defaults to enforce", func(t *testing.T) {
		os.Clearenv()

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "enforce", cfg.ToolEnforcementMode)
	})

	t.Run("rejects invalid mode", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_TOOL_ENFORCEMENT", "invalid")
		defer os.Unsetenv("CHATPLATFORM_TOOL_ENFORCEMENT")

		_, err := Load()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid tool enforcement mode")
	})
}

func TestKnownTools(t *testing.T) {
	t.Run("defaults to empty", func(t *testing.T) {
		os.Clearenv()

		cfg, err := Load()
		require.NoError(t, err)
		assert.Empty(t, cfg.KnownTools)
	})

	t.Run("parses comma-separated", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_KNOWN_TOOLS", "weather_lookup,calculator,search")
		defer os.Unsetenv("CHATPLATFORM_KNOWN_TOOLS")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, []string{"weather_lookup", "calculator", "search"}, cfg.KnownTools)
	})
}

func TestValidateSecurity(t *testing.T) {
	// A fully-hardened config used as the baseline for "secure" cases.
	secure := func() *Config {
		return &Config{
			Mode:              "standard",
			EncryptionKey:     strings.Repeat("ab", 32), // valid 32-byte (64 hex) key
			DB:                DatabaseConfig{Password: "s3cret", SSLMode: "require"},
			Keycloak:          KeycloakConfig{URL: "https://kc.example.com", ClientSecret: "real-secret"},
			SpiceDB:           SpiceDBConfig{Token: "real-token", Insecure: false},
			Vault:             VaultConfig{Token: "real-vault-token"},
			AdminStepUpMinACR: "aal2", // required in non-dev (TM-004)
		}
	}

	t.Run("dev mode skips all checks", func(t *testing.T) {
		c := secure()
		c.Mode = "dev"
		c.DB.Password = devDBPassword
		c.DB.SSLMode = insecureSSLMode
		c.SpiceDB.Insecure = true
		c.SpiceDB.Token = devSpiceDBToken
		c.Vault.Token = devVaultToken
		c.Keycloak.ClientSecret = devClientSecret
		c.Keycloak.URL = devKeycloakURL
		assert.NoError(t, c.ValidateSecurity())
	})

	t.Run("hardened standard config passes", func(t *testing.T) {
		assert.NoError(t, secure().ValidateSecurity())
	})

	t.Run("hardened scaled config passes", func(t *testing.T) {
		c := secure()
		c.Mode = "scaled"
		assert.NoError(t, c.ValidateSecurity())
	})

	cases := map[string]func(*Config){
		"dev db password":        func(c *Config) { c.DB.Password = devDBPassword },
		"dev client secret":      func(c *Config) { c.Keycloak.ClientSecret = devClientSecret },
		"dev spicedb token":      func(c *Config) { c.SpiceDB.Token = devSpiceDBToken },
		"dev vault token":        func(c *Config) { c.Vault.Token = devVaultToken },
		"dev keycloak url":       func(c *Config) { c.Keycloak.URL = devKeycloakURL },
		"sslmode disable":        func(c *Config) { c.DB.SSLMode = insecureSSLMode },
		"spicedb insecure true":  func(c *Config) { c.SpiceDB.Insecure = true },
		"missing encryption key": func(c *Config) { c.EncryptionKey = "" },
		"short encryption key":   func(c *Config) { c.EncryptionKey = "abcd" },
		"non-hex encryption key": func(c *Config) { c.EncryptionKey = strings.Repeat("zz", 32) },
		"plaintext keycloak url": func(c *Config) { c.Keycloak.URL = "http://keycloak.internal:8080" },
		"plaintext external url": func(c *Config) { c.ExternalURL = "http://chat.example.com" },
		"rag without auth":       func(c *Config) { c.RAG.Addr = "sidecar:50052" },
	}
	for name, mutate := range cases {
		t.Run("standard rejects "+name, func(t *testing.T) {
			c := secure()
			mutate(c)
			err := c.ValidateSecurity()
			require.Error(t, err)
			assert.Contains(t, err.Error(), "insecure configuration")
		})
	}

	t.Run("reports all problems at once", func(t *testing.T) {
		c := secure()
		c.DB.Password = devDBPassword
		c.SpiceDB.Insecure = true
		err := c.ValidateSecurity()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "CHATPLATFORM_DB_PASSWORD")
		assert.Contains(t, err.Error(), "CHATPLATFORM_SPICEDB_INSECURE")
	})
}

func TestRuntimeMode_Dev(t *testing.T) {
	os.Clearenv()
	os.Setenv("CHATPLATFORM_MODE", "dev")
	defer os.Unsetenv("CHATPLATFORM_MODE")

	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, "dev", cfg.Mode)
	// Dev mode still uses the postgres/oidc/spicedb providers.
	assert.Equal(t, "oidc", cfg.Providers.Auth)
	assert.Equal(t, "spicedb", cfg.Providers.Authz)
	assert.NoError(t, cfg.ValidateSecurity())
}

func TestBootstrapAdmins(t *testing.T) {
	t.Run("parses comma-separated UUIDs", func(t *testing.T) {
		os.Clearenv()
		os.Setenv("CHATPLATFORM_BOOTSTRAP_ADMINS", "11111111-1111-1111-1111-111111111111, 22222222-2222-2222-2222-222222222222")
		defer os.Unsetenv("CHATPLATFORM_BOOTSTRAP_ADMINS")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, []string{
			"11111111-1111-1111-1111-111111111111",
			"22222222-2222-2222-2222-222222222222",
		}, cfg.BootstrapAdmins)
	})

	t.Run("defaults to empty", func(t *testing.T) {
		os.Clearenv()
		cfg, err := Load()
		require.NoError(t, err)
		assert.Empty(t, cfg.BootstrapAdmins)
	})
}

func TestAdminStepUpMaxAge(t *testing.T) {
	t.Run("default 5m", func(t *testing.T) {
		os.Unsetenv("CHATPLATFORM_ADMIN_STEPUP_MAX_AGE")
		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, 5*time.Minute, cfg.AdminStepUpMaxAge)
	})
	t.Run("override", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_ADMIN_STEPUP_MAX_AGE", "90s")
		defer os.Unsetenv("CHATPLATFORM_ADMIN_STEPUP_MAX_AGE")
		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, 90*time.Second, cfg.AdminStepUpMaxAge)
	})
}

func TestAdminStepUpMinACR(t *testing.T) {
	t.Run("default empty", func(t *testing.T) {
		os.Unsetenv("CHATPLATFORM_ADMIN_STEPUP_MIN_ACR")
		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "", cfg.AdminStepUpMinACR)
	})
	t.Run("override", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_ADMIN_STEPUP_MIN_ACR", "aal2")
		defer os.Unsetenv("CHATPLATFORM_ADMIN_STEPUP_MIN_ACR")
		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "aal2", cfg.AdminStepUpMinACR)
	})
}

func TestValidateSecurity_StepUp(t *testing.T) {
	// Mandatory MFA step-up (TM-004): in non-dev modes an unset AdminStepUpMinACR
	// fails closed (fatal config error) so sensitive admin actions can never run
	// without MFA. In dev mode it is permissive.
	secure := func() *Config {
		return &Config{
			Mode:              "standard",
			EncryptionKey:     strings.Repeat("ab", 32), // valid 32-byte (64 hex) key
			DB:                DatabaseConfig{Password: "s3cret", SSLMode: "require"},
			Keycloak:          KeycloakConfig{URL: "https://kc.example.com", ClientSecret: "real-secret"},
			SpiceDB:           SpiceDBConfig{Token: "real-token", Insecure: false},
			Vault:             VaultConfig{Token: "real-vault-token"},
			AdminStepUpMinACR: "", // unset — should be a fatal error in non-dev
		}
	}

	t.Run("unset AdminStepUpMinACR in standard mode is a fatal error", func(t *testing.T) {
		c := secure()
		err := c.ValidateSecurity()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "CHATPLATFORM_ADMIN_STEPUP_MIN_ACR")
	})

	t.Run("unset AdminStepUpMinACR in scaled mode is a fatal error", func(t *testing.T) {
		c := secure()
		c.Mode = "scaled"
		err := c.ValidateSecurity()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "CHATPLATFORM_ADMIN_STEPUP_MIN_ACR")
	})

	t.Run("set AdminStepUpMinACR in standard mode is OK", func(t *testing.T) {
		c := secure()
		c.AdminStepUpMinACR = "aal2"
		assert.NoError(t, c.ValidateSecurity())
	})

	t.Run("unset AdminStepUpMinACR in dev mode is allowed", func(t *testing.T) {
		c := secure()
		c.Mode = "dev"
		c.AdminStepUpMinACR = ""
		assert.NoError(t, c.ValidateSecurity())
	})
}
