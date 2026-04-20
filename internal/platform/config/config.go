package config

import (
	"fmt"
	"os"
	"strconv"
)

// Config holds all application configuration
type Config struct {
	DB         DatabaseConfig
	Keycloak   KeycloakConfig
	SpiceDB    SpiceDBConfig
	Vault      VaultConfig
	OTLP       OTLPConfig
	RAG        RAGConfig
	Upload     UploadConfig
	ListenAddr string
}

type DatabaseConfig struct {
	Host     string
	Port     int
	Name     string
	User     string
	Password string
	SSLMode  string
}

type KeycloakConfig struct {
	URL          string
	Realm        string
	ClientID     string
	ClientSecret string
}

type SpiceDBConfig struct {
	Endpoint string
	Token    string
	Insecure bool
}

type VaultConfig struct {
	Addr  string
	Token string
}

type OTLPConfig struct {
	Endpoint string
}

type RAGConfig struct {
	Addr string
}

type UploadConfig struct {
	Dir string
}

// Load reads configuration from environment variables
func Load() (*Config, error) {
	dbPort, err := strconv.Atoi(getEnvOrDefault("CHATPLATFORM_DB_PORT", "5432"))
	if err != nil {
		return nil, fmt.Errorf("invalid CHATPLATFORM_DB_PORT: %w", err)
	}

	spicedbInsecure := getEnvOrDefault("CHATPLATFORM_SPICEDB_INSECURE", "false") == "true"

	cfg := &Config{
		DB: DatabaseConfig{
			Host:     getEnvOrDefault("CHATPLATFORM_DB_HOST", "localhost"),
			Port:     dbPort,
			Name:     getEnvOrDefault("CHATPLATFORM_DB_NAME", "chatplatform"),
			User:     getEnvOrDefault("CHATPLATFORM_DB_USER", "chatplatform"),
			Password: getEnvOrDefault("CHATPLATFORM_DB_PASSWORD", "devpassword"),
			SSLMode:  getEnvOrDefault("CHATPLATFORM_DB_SSLMODE", "disable"),
		},
		Keycloak: KeycloakConfig{
			URL:          getEnvOrDefault("CHATPLATFORM_KEYCLOAK_URL", "http://localhost:8180"),
			Realm:        getEnvOrDefault("CHATPLATFORM_KEYCLOAK_REALM", "chatplatform"),
			ClientID:     getEnvOrDefault("CHATPLATFORM_KEYCLOAK_CLIENT_ID", "chatplatform-app"),
			ClientSecret: getEnvOrDefault("CHATPLATFORM_KEYCLOAK_CLIENT_SECRET", "dev-client-secret"),
		},
		SpiceDB: SpiceDBConfig{
			Endpoint: getEnvOrDefault("CHATPLATFORM_SPICEDB_ENDPOINT", "localhost:50051"),
			Token:    getEnvOrDefault("CHATPLATFORM_SPICEDB_TOKEN", "chatplatform-dev-token"),
			Insecure: spicedbInsecure,
		},
		Vault: VaultConfig{
			Addr:  os.Getenv("CHATPLATFORM_VAULT_ADDR"),
			Token: os.Getenv("CHATPLATFORM_VAULT_TOKEN"),
		},
		OTLP: OTLPConfig{
			Endpoint: os.Getenv("CHATPLATFORM_OTLP_ENDPOINT"),
		},
		RAG: RAGConfig{
			Addr: getEnvOrDefault("CHATPLATFORM_RAG_ADDR", "localhost:50052"),
		},
		Upload: UploadConfig{
			Dir: getEnvOrDefault("CHATPLATFORM_UPLOAD_DIR", "data/uploads/"),
		},
		ListenAddr: getEnvOrDefault("CHATPLATFORM_LISTEN_ADDR", ":8080"),
	}

	return cfg, nil
}

func getEnvOrDefault(key, defaultValue string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultValue
}
