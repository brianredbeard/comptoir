//go:build integration

package integration

import (
	"fmt"
	"os"
	"testing"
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
}

var cfg Config

func TestMain(m *testing.M) {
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
