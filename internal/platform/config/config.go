package config

import (
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all application configuration
// DefaultCSP is a Content-Security-Policy suitable for the bundled Vite/React +
// PatternFly SPA: scripts are external same-origin modules ('self'); inline
// styles are required by the component libraries ('unsafe-inline'); the API is
// same-origin (connect-src 'self'); framing and plugins are denied. Override
// with CHATPLATFORM_CSP (empty string disables the header).
const DefaultCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data:; font-src 'self' data:; connect-src 'self'; " +
	"frame-ancestors 'none'; base-uri 'self'; form-action 'self'; object-src 'none'"

// Known dev-only default secrets. These are applied as fallbacks in dev mode but
// are rejected by ValidateSecurity() in standard/scaled modes (see TM-002).
const (
	devDBPassword   = "devpassword"
	devClientSecret = "dev-client-secret"
	devSpiceDBToken = "chatplatform-dev-token"
	devVaultToken   = "dev-token"
	devKeycloakURL  = "http://localhost:8180"
	insecureSSLMode = "disable"
)

type Config struct {
	Mode                     string
	Providers                ProvidersConfig
	ExternalURL              string
	EncryptionKey            string // CHATPLATFORM_ENCRYPTION_KEY: 32-byte AES-256 key (64 hex) for credential-at-rest encryption
	DB                       DatabaseConfig
	Keycloak                 KeycloakConfig
	SpiceDB                  SpiceDBConfig
	Vault                    VaultConfig
	OTLP                     OTLPConfig
	RAG                      RAGConfig
	Upload                   UploadConfig
	ListenAddr               string
	CSP                      string        // Content-Security-Policy header value ("" disables). Override via CHATPLATFORM_CSP.
	RateLimitRPS             int           // per-IP requests/sec (<=0 disables). Default 20.
	RateLimitBurst           int           // per-IP burst. Default 40.
	MCPAllowedHosts          []string      // hostnames allowed to bypass SSRF check for MCP proxying
	ProviderAllowedHosts     []string      // provider endpoint hostnames exempt from the SSRF private/loopback block (TM-022)
	TrustedProxies           []string      // CIDRs/IPs whose X-Forwarded-For/X-Real-IP is trusted (TM-012)
	WorkspaceEnforcementMode string        // log, warn, or enforce (default: log)
	ToolEnforcementMode      string        // log, warn, or enforce (default: log)
	KnownTools               []string      // tool function names with SpiceDB identity (seeded at bootstrap)
	BootstrapAdmins          []string      // user UUIDs granted platform:system#bootstrap_admin (CHATPLATFORM_BOOTSTRAP_ADMINS) — TM-004 break-glass
	AdminStepUpMaxAge        time.Duration // max age for step-up session auth (default 5m)
	AdminStepUpMinACR        string        // required ACR for admin step-up ("" disables the check); CHATPLATFORM_ADMIN_STEPUP_MIN_ACR
}

// ProvidersConfig defines runtime provider selections
type ProvidersConfig struct {
	Auth    string // oidc
	Authz   string // spicedb
	Session string // postgres
	DB      string // postgres
	RAG     string // disabled, sidecar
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
	// AcceptedAudiences are additional aud/azp values accepted on bearer access
	// tokens (beyond ClientID). Comma-separated in CHATPLATFORM_ACCEPTED_AUDIENCES.
	AcceptedAudiences []string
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
	// AuthToken is the shared-secret sent to the sidecar (x-sidecar-token). N1.
	AuthToken string
	// mTLS material for the sidecar connection (optional).
	TLSCAFile   string
	TLSCertFile string
	TLSKeyFile  string
}

type UploadConfig struct {
	Dir string
}

// Load reads configuration from environment variables
func Load() (*Config, error) {
	// Runtime mode
	mode := getEnvOrDefault("CHATPLATFORM_MODE", "standard")
	if err := validateMode(mode); err != nil {
		return nil, err
	}

	// Provider defaults based on mode
	providers := defaultProviders(mode)

	// Allow explicit provider overrides
	if v := os.Getenv("CHATPLATFORM_AUTH_PROVIDER"); v != "" {
		providers.Auth = v
	}
	if v := os.Getenv("CHATPLATFORM_AUTHZ_PROVIDER"); v != "" {
		providers.Authz = v
	}
	if v := os.Getenv("CHATPLATFORM_SESSION_PROVIDER"); v != "" {
		providers.Session = v
	}
	if v := os.Getenv("CHATPLATFORM_DB_PROVIDER"); v != "" {
		providers.DB = v
	}
	if v := os.Getenv("CHATPLATFORM_RAG_PROVIDER"); v != "" {
		providers.RAG = v
	}

	dbPort, err := strconv.Atoi(getEnvOrDefault("CHATPLATFORM_DB_PORT", "5432"))
	if err != nil {
		return nil, fmt.Errorf("invalid CHATPLATFORM_DB_PORT: %w", err)
	}

	spicedbInsecure := getEnvOrDefault("CHATPLATFORM_SPICEDB_INSECURE", "false") == "true"

	cfg := &Config{
		Mode:          mode,
		Providers:     providers,
		ExternalURL:   os.Getenv("CHATPLATFORM_EXTERNAL_URL"),
		EncryptionKey: os.Getenv("CHATPLATFORM_ENCRYPTION_KEY"),
		DB: DatabaseConfig{
			Host:     getEnvOrDefault("CHATPLATFORM_DB_HOST", "localhost"),
			Port:     dbPort,
			Name:     getEnvOrDefault("CHATPLATFORM_DB_NAME", "chatplatform"),
			User:     getEnvOrDefault("CHATPLATFORM_DB_USER", "chatplatform"),
			Password: getEnvOrDefault("CHATPLATFORM_DB_PASSWORD", devDBPassword),
			SSLMode:  getEnvOrDefault("CHATPLATFORM_DB_SSLMODE", insecureSSLMode),
		},
		Keycloak: KeycloakConfig{
			URL:               getEnvOrDefault("CHATPLATFORM_KEYCLOAK_URL", devKeycloakURL),
			Realm:             getEnvOrDefault("CHATPLATFORM_KEYCLOAK_REALM", "chatplatform"),
			ClientID:          getEnvOrDefault("CHATPLATFORM_KEYCLOAK_CLIENT_ID", "chatplatform-app"),
			ClientSecret:      getEnvOrDefault("CHATPLATFORM_KEYCLOAK_CLIENT_SECRET", devClientSecret),
			AcceptedAudiences: splitAndTrim(os.Getenv("CHATPLATFORM_ACCEPTED_AUDIENCES")),
		},
		SpiceDB: SpiceDBConfig{
			Endpoint: getEnvOrDefault("CHATPLATFORM_SPICEDB_ENDPOINT", "localhost:50051"),
			Token:    getEnvOrDefault("CHATPLATFORM_SPICEDB_TOKEN", devSpiceDBToken),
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
			Addr:        os.Getenv("CHATPLATFORM_RAG_ADDR"),
			AuthToken:   os.Getenv("CHATPLATFORM_SIDECAR_AUTH_TOKEN"),
			TLSCAFile:   os.Getenv("CHATPLATFORM_SIDECAR_TLS_CA_FILE"),
			TLSCertFile: os.Getenv("CHATPLATFORM_SIDECAR_TLS_CLIENT_CERT_FILE"),
			TLSKeyFile:  os.Getenv("CHATPLATFORM_SIDECAR_TLS_CLIENT_KEY_FILE"),
		},
		Upload: UploadConfig{
			Dir: getEnvOrDefault("CHATPLATFORM_UPLOAD_DIR", "data/uploads/"),
		},
		ListenAddr:               getEnvOrDefault("CHATPLATFORM_LISTEN_ADDR", ":8080"),
		CSP:                      getEnvOrDefault("CHATPLATFORM_CSP", DefaultCSP),
		RateLimitRPS:             getEnvIntOrDefault("CHATPLATFORM_RATE_LIMIT_RPS", 20),
		RateLimitBurst:           getEnvIntOrDefault("CHATPLATFORM_RATE_LIMIT_BURST", 40),
		MCPAllowedHosts:          parseCommaSeparated(os.Getenv("CHATPLATFORM_MCP_ALLOWED_HOSTS")),
		ProviderAllowedHosts:     parseCommaSeparated(os.Getenv("CHATPLATFORM_PROVIDER_ALLOWED_HOSTS")),
		TrustedProxies:           parseCommaSeparated(os.Getenv("CHATPLATFORM_TRUSTED_PROXIES")),
		WorkspaceEnforcementMode: getEnvOrDefault("CHATPLATFORM_WORKSPACE_ENFORCEMENT", "enforce"),
		ToolEnforcementMode:      getEnvOrDefault("CHATPLATFORM_TOOL_ENFORCEMENT", "enforce"),
		KnownTools:               parseCommaSeparated(os.Getenv("CHATPLATFORM_KNOWN_TOOLS")),
		BootstrapAdmins:          parseCommaSeparated(os.Getenv("CHATPLATFORM_BOOTSTRAP_ADMINS")),
		AdminStepUpMaxAge:        parseDurationDefault(os.Getenv("CHATPLATFORM_ADMIN_STEPUP_MAX_AGE"), 5*time.Minute),
		AdminStepUpMinACR:        os.Getenv("CHATPLATFORM_ADMIN_STEPUP_MIN_ACR"),
	}

	// Validate enforcement modes
	if err := validateWorkspaceEnforcement(cfg.WorkspaceEnforcementMode); err != nil {
		return nil, err
	}
	if err := validateEnforcementMode(cfg.ToolEnforcementMode, "tool"); err != nil {
		return nil, err
	}

	return cfg, nil
}

func validateMode(mode string) error {
	switch mode {
	case "dev", "standard", "scaled":
		return nil
	default:
		return fmt.Errorf("invalid mode %q: must be dev, standard, or scaled", mode)
	}
}

// ValidateSecurity fails closed on insecure configuration in non-dev modes. It
// rejects any secret still set to a known dev default, plaintext database
// transport (sslmode=disable), and the insecure SpiceDB channel. In dev mode it
// is a no-op so the local stack can keep using dev defaults. Addresses TM-002.
func (c *Config) ValidateSecurity() error {
	if c.Mode == "dev" {
		return nil
	}

	var problems []string
	if c.DB.Password == devDBPassword {
		problems = append(problems, "CHATPLATFORM_DB_PASSWORD is the known dev default")
	}
	if c.Keycloak.ClientSecret == devClientSecret {
		problems = append(problems, "CHATPLATFORM_KEYCLOAK_CLIENT_SECRET is the known dev default")
	}
	if c.SpiceDB.Token == devSpiceDBToken {
		problems = append(problems, "CHATPLATFORM_SPICEDB_TOKEN is the known dev default")
	}
	if c.Vault.Token == devVaultToken {
		problems = append(problems, "CHATPLATFORM_VAULT_TOKEN is the known dev default")
	}
	if c.Keycloak.URL == devKeycloakURL {
		problems = append(problems, "CHATPLATFORM_KEYCLOAK_URL is the known dev default")
	}
	if u, err := url.Parse(c.Keycloak.URL); err != nil || u.Scheme != "https" || u.Host == "" {
		problems = append(problems, "CHATPLATFORM_KEYCLOAK_URL must be an absolute https URL outside dev")
	}
	if c.ExternalURL != "" {
		if u, err := url.Parse(c.ExternalURL); err != nil || u.Scheme != "https" || u.Host == "" {
			problems = append(problems, "CHATPLATFORM_EXTERNAL_URL must be an absolute https URL")
		}
	}
	if c.RAG.Addr != "" && c.RAG.AuthToken == "" &&
		(c.RAG.TLSCertFile == "" || c.RAG.TLSKeyFile == "" || c.RAG.TLSCAFile == "") {
		problems = append(problems, "RAG sidecar requires CHATPLATFORM_SIDECAR_AUTH_TOKEN or mTLS client credentials")
	}
	if c.DB.SSLMode == insecureSSLMode {
		problems = append(problems, "CHATPLATFORM_DB_SSLMODE=disable disables database transport encryption")
	}
	if c.SpiceDB.Insecure {
		problems = append(problems, "CHATPLATFORM_SPICEDB_INSECURE=true disables SpiceDB transport encryption")
	}
	// The encryption key protects provider credentials at rest (AES-256-GCM).
	// Outside dev it must be present and a valid 32-byte (64 hex char) key so a
	// missing/malformed key fails closed at startup rather than silently at the
	// first credential write, and so a copied dev config can't run without one
	// being set (TM-008).
	if c.EncryptionKey == "" {
		problems = append(problems, "CHATPLATFORM_ENCRYPTION_KEY is not set")
	} else if key, err := hex.DecodeString(c.EncryptionKey); err != nil || len(key) != 32 {
		problems = append(problems, "CHATPLATFORM_ENCRYPTION_KEY must be 64 hex characters (32-byte AES-256 key)")
	}

	// Mandatory MFA step-up for sensitive admin actions. The chosen posture is
	// "both": platform admin authority is granted out-of-band AND privileged admin
	// operations require a fresh, high-ACR (MFA) step-up. Outside dev this fails
	// closed — an unset required ACR would silently let admin actions run without
	// MFA, so a missing value is a fatal config error rather than a warning
	// (TM-004). Dev mode returned nil above, so local stacks stay permissive.
	if c.AdminStepUpMinACR == "" {
		problems = append(problems, "CHATPLATFORM_ADMIN_STEPUP_MIN_ACR is not set (required in non-dev modes so sensitive admin actions demand MFA step-up)")
	}

	if len(problems) > 0 {
		return fmt.Errorf("insecure configuration in %q mode (set real values or use CHATPLATFORM_MODE=dev for local development): %s",
			c.Mode, strings.Join(problems, "; "))
	}

	return nil
}

func defaultProviders(mode string) ProvidersConfig {
	switch mode {
	case "dev", "standard", "scaled":
		return ProvidersConfig{
			Auth:    "oidc",
			Authz:   "spicedb",
			Session: "postgres",
			DB:      "postgres",
			RAG:     "sidecar",
		}
	default:
		// Fallback to standard (already validated)
		return ProvidersConfig{
			Auth:    "oidc",
			Authz:   "spicedb",
			Session: "postgres",
			DB:      "postgres",
			RAG:     "sidecar",
		}
	}
}

// splitAndTrim splits a comma-separated env value into trimmed, non-empty items.
func splitAndTrim(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// getEnvIntOrDefault parses an int env var, returning defaultValue if unset or invalid.
func getEnvIntOrDefault(key string, defaultValue int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return defaultValue
}

func getEnvOrDefault(key, defaultValue string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultValue
}

func parseCommaSeparated(s string) []string {
	if s == "" {
		return nil
	}
	var result []string
	for _, part := range strings.Split(s, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func validateWorkspaceEnforcement(mode string) error {
	return validateEnforcementMode(mode, "workspace")
}

func validateEnforcementMode(mode, name string) error {
	switch mode {
	case "log", "warn", "enforce":
		return nil
	default:
		return fmt.Errorf("invalid %s enforcement mode %q: must be log, warn, or enforce", name, mode)
	}
}

// parseDurationDefault parses a duration string, returning defaultValue if empty or invalid.
func parseDurationDefault(s string, defaultValue time.Duration) time.Duration {
	if s == "" {
		return defaultValue
	}
	if d, err := time.ParseDuration(s); err == nil {
		return d
	}
	return defaultValue
}
