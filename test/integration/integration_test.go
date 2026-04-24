//go:build integration

package integration

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Config holds connection settings for dev services.
// Loaded from environment variables (set in .env.dev).
type Config struct {
	// PostgreSQL
	DBHost     string
	DBPort     string
	DBName     string
	DBUser     string
	DBPassword string
	DBSSLMode  string

	// Keycloak
	KeycloakURL          string
	KeycloakRealm        string
	KeycloakClientID     string
	KeycloakClientSecret string

	// SpiceDB
	SpiceDBEndpoint string
	SpiceDBToken    string
	SpiceDBInsecure bool

	// Encryption (for provider credential decryption)
	EncryptionKey string
}

var cfg Config

func TestMain(m *testing.M) {
	// Defaults are localhost — override via CHATPLATFORM_DB_HOST etc. or `source .env.dev`.
	// `make test-integration` sources .env.dev automatically.
	cfg = Config{
		DBHost:               envOrDefault("CHATPLATFORM_DB_HOST", "localhost"),
		DBPort:               envOrDefault("CHATPLATFORM_DB_PORT", "5432"),
		DBName:               envOrDefault("CHATPLATFORM_DB_NAME", "chatplatform"),
		DBUser:               envOrDefault("CHATPLATFORM_DB_USER", "chatplatform"),
		DBPassword:           envOrDefault("CHATPLATFORM_DB_PASSWORD", "devpassword"),
		DBSSLMode:            envOrDefault("CHATPLATFORM_DB_SSLMODE", "disable"),
		KeycloakURL:          envOrDefault("CHATPLATFORM_KEYCLOAK_URL", "http://localhost:8180"),
		KeycloakRealm:        envOrDefault("CHATPLATFORM_KEYCLOAK_REALM", "chatplatform"),
		KeycloakClientID:     envOrDefault("CHATPLATFORM_KEYCLOAK_CLIENT_ID", "chatplatform-app"),
		KeycloakClientSecret: envOrDefault("CHATPLATFORM_KEYCLOAK_CLIENT_SECRET", "dev-client-secret"),
		SpiceDBEndpoint:      envOrDefault("CHATPLATFORM_SPICEDB_ENDPOINT", "localhost:50051"),
		SpiceDBToken:         envOrDefault("CHATPLATFORM_SPICEDB_TOKEN", "chatplatform-dev-token"),
		SpiceDBInsecure:      envOrDefault("CHATPLATFORM_SPICEDB_INSECURE", "true") == "true",
		EncryptionKey:        envOrDefault("CHATPLATFORM_ENCRYPTION_KEY", ""),
	}

	os.Exit(m.Run())
}

func (c Config) dbConnString() string {
	return fmt.Sprintf(
		"postgres://%s:%s@%s:%s/%s?sslmode=%s",
		c.DBUser, c.DBPassword, c.DBHost, c.DBPort, c.DBName, c.DBSSLMode,
	)
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// requireExecutionProvider skips the test if no execution-ready provider is configured.
// Validates both environment variables AND database state to ensure an enabled model exists.
// Returns the model ID to use for test execution.
func requireExecutionProvider(t *testing.T) string {
	t.Helper()

	// Check provider API keys first
	hasProviderKey := os.Getenv("OPENAI_API_KEY") != "" ||
		os.Getenv("ANTHROPIC_API_KEY") != "" ||
		os.Getenv("GEMINI_API_KEY") != "" ||
		os.Getenv("CHATPLATFORM_TEST_PROVIDER_ENABLED") == "true"

	if !hasProviderKey {
		t.Skip("Execution provider not configured — set OPENAI_API_KEY, ANTHROPIC_API_KEY, GEMINI_API_KEY, or CHATPLATFORM_TEST_PROVIDER_ENABLED=true")
	}

	// Validate DB has at least one enabled model
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, cfg.dbConnString())
	if err != nil {
		t.Skipf("Database not available for provider validation: %v", err)
	}
	defer pool.Close()

	var modelID string
	err = pool.QueryRow(ctx, `
		SELECT mp.name || '/' || pm.model_id
		FROM provider_models pm
		JOIN model_providers mp ON pm.provider_id = mp.id
		WHERE pm.is_enabled = true AND mp.is_enabled = true
		ORDER BY mp.name, pm.model_id LIMIT 1
	`).Scan(&modelID)
	if err != nil {
		t.Skip("No enabled model found in database — configure at least one enabled provider with enabled models")
	}

	// CHATPLATFORM_TEST_MODEL_ID can override the DB-resolved model
	if override := os.Getenv("CHATPLATFORM_TEST_MODEL_ID"); override != "" {
		return override
	}

	return modelID
}
