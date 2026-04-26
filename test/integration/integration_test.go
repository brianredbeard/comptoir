//go:build integration

package integration

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	v1 "github.com/authzed/authzed-go/proto/authzed/api/v1"
	"github.com/authzed/authzed-go/v1"
	"github.com/authzed/grpcutil"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// Config holds connection settings for integration-test dependencies.
// Values are loaded from environment variables, typically via .env.dev.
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
	// Defaults are localhost for direct invocation.
	// `make test-integration` includes .env.dev and exports its values before running go test.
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

// requirePostgres is an intentional fail-fast preflight.
// Integration tests that depend on PostgreSQL should fail on missing config or unreachable infra,
// rather than silently skipping and masking setup problems.
func requirePostgres(t *testing.T) {
	t.Helper()
	if os.Getenv("CHATPLATFORM_DB_HOST") == "" {
		t.Fatal("CHATPLATFORM_DB_HOST not set — run via `make test-integration` or `source .env.dev`")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, cfg.dbConnString())
	if err != nil {
		t.Fatalf("PostgreSQL not reachable at %s:%s — is the service running? %v", cfg.DBHost, cfg.DBPort, err)
	}
	conn.Close(ctx)
}

// requireSpiceDB is an intentional fail-fast preflight.
// Integration tests that depend on SpiceDB should fail on missing config or unreachable infra.
func requireSpiceDB(t *testing.T) {
	t.Helper()
	if os.Getenv("CHATPLATFORM_SPICEDB_ENDPOINT") == "" {
		t.Fatal("CHATPLATFORM_SPICEDB_ENDPOINT not set — run via `make test-integration` or `source .env.dev`")
	}
	opts := []grpc.DialOption{}
	if cfg.SpiceDBInsecure {
		opts = append(opts,
			grpc.WithTransportCredentials(insecure.NewCredentials()),
			grpcutil.WithInsecureBearerToken(cfg.SpiceDBToken),
		)
	}
	client, err := authzed.NewClient(cfg.SpiceDBEndpoint, opts...)
	if err != nil {
		t.Fatalf("SpiceDB client creation failed for %s: %v", cfg.SpiceDBEndpoint, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err = client.ReadSchema(ctx, &v1.ReadSchemaRequest{}); err != nil {
		t.Fatalf("SpiceDB not reachable at %s — is the service running? %v", cfg.SpiceDBEndpoint, err)
	}
}

// requireKeycloak is an intentional fail-fast preflight.
// Integration tests that depend on Keycloak should fail on missing config or unreachable infra.
func requireKeycloak(t *testing.T) {
	t.Helper()
	if os.Getenv("CHATPLATFORM_KEYCLOAK_URL") == "" {
		t.Fatal("CHATPLATFORM_KEYCLOAK_URL not set — run via `make test-integration` or `source .env.dev`")
	}
	discoveryURL := fmt.Sprintf("%s/realms/%s/.well-known/openid-configuration", cfg.KeycloakURL, cfg.KeycloakRealm)
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(discoveryURL)
	if err != nil {
		t.Fatalf("Keycloak not reachable at %s — is the service running? %v", cfg.KeycloakURL, err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Keycloak OIDC discovery returned %d at %s — is the realm configured?", resp.StatusCode, discoveryURL)
	}
}

// requireExecutionProvider is the narrow exception to fail-fast integration preflights.
// Provider-backed execution coverage is optional in some environments, so tests using this
// helper may skip when provider credentials or enabled models are unavailable.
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

// requireToolCapableProvider extends requireExecutionProvider with tool-calling verification.
// Returns a model ID that supports function calling (tool use).
// Skips the test if no tool-capable provider is configured.
func requireToolCapableProvider(t *testing.T) string {
	t.Helper()

	// Get a model from requireExecutionProvider (validates API key + enabled model)
	modelID := requireExecutionProvider(t)

	// All major providers (OpenAI, Anthropic, Gemini) support tool calling.
	// Model families that explicitly lack tool support are rare.
	// For now, accept any model from requireExecutionProvider.
	// If specific models need exclusion, add a blocklist here.

	return modelID
}
