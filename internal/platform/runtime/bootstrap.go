package runtime

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/platform/config"
	"github.com/redhat/chatplatform/internal/platform/db"
	"github.com/redhat/chatplatform/internal/rebac"
)

// Runtime holds all bootstrapped services and runtime configuration
type Runtime struct {
	Mode           string
	Health         HealthReport
	Capabilities   Capabilities
	DB             DBConnection
	SessionStore   auth.SessionStoreInterface
	AuthProvider   auth.Provider
	AuthzChecker   rebac.Checker
}

// DBConnection represents either Postgres or SQLite connection
type DBConnection struct {
	Pool     *db.Pool     // Postgres connection (nil in LOCAL mode)
	SQLite   *db.SQLiteDB // SQLite connection (nil in STANDARD/SCALED modes)
}

// Bootstrap constructs all runtime services from configuration
func Bootstrap(ctx context.Context, cfg *config.Config) (*Runtime, error) {
	// Validate mode
	if !IsValidMode(cfg.Mode) {
		return nil, fmt.Errorf("invalid mode %q: must be local, standard, or scaled", cfg.Mode)
	}

	rt := &Runtime{
		Mode:         cfg.Mode,
		Health:       NewHealthReport(cfg.Mode, cfg.Providers),
		Capabilities: GetCapabilities(cfg.Mode),
	}

	// Initialize database based on provider
	if err := initDB(ctx, cfg, rt); err != nil {
		return nil, err
	}

	// Initialize session store based on provider
	if err := initSessionStore(ctx, cfg, rt); err != nil {
		return nil, err
	}

	// Initialize auth provider based on mode
	if err := initAuthProvider(ctx, cfg, rt); err != nil {
		return nil, err
	}

	// Initialize authz checker based on provider
	if err := initAuthzChecker(ctx, cfg, rt); err != nil {
		return nil, err
	}

	return rt, nil
}

func initDB(ctx context.Context, cfg *config.Config, rt *Runtime) error {
	switch cfg.Providers.DB {
	case DBProviderPostgres:
		connStr := db.ConnString(
			cfg.DB.Host,
			fmt.Sprintf("%d", cfg.DB.Port),
			cfg.DB.Name,
			cfg.DB.User,
			cfg.DB.Password,
			cfg.DB.SSLMode,
		)
		pool, err := db.NewPool(ctx, connStr)
		if err != nil {
			return fmt.Errorf("postgres connection failed: %w", err)
		}
		rt.DB.Pool = pool
		return nil

	case DBProviderSQLite:
		sqliteDB, err := db.NewSQLiteDB(ctx, cfg.SQLitePath)
		if err != nil {
			return fmt.Errorf("sqlite connection failed: %w", err)
		}
		rt.DB.SQLite = sqliteDB

		// Run SQLite migrations (bootstrap schema)
		if err := runSQLiteMigrations(ctx, sqliteDB.DB); err != nil {
			return fmt.Errorf("sqlite migrations failed: %w", err)
		}
		return nil

	default:
		return fmt.Errorf("unknown db provider: %s", cfg.Providers.DB)
	}
}

func initSessionStore(ctx context.Context, cfg *config.Config, rt *Runtime) error {
	switch cfg.Providers.Session {
	case SessionProviderMemory:
		rt.SessionStore = auth.NewMemorySessionStore()
		return nil

	case SessionProviderPostgres:
		if rt.DB.Pool == nil {
			return fmt.Errorf("postgres session provider requires postgres database")
		}
		rt.SessionStore = auth.NewPostgresSessionStore(rt.DB.Pool.Pool)
		return nil

	default:
		return fmt.Errorf("unknown session provider: %s", cfg.Providers.Session)
	}
}

func initAuthProvider(ctx context.Context, cfg *config.Config, rt *Runtime) error {
	switch cfg.Providers.Auth {
	case AuthProviderLocal:
		if rt.DB.SQLite == nil {
			return fmt.Errorf("local auth requires sqlite database")
		}
		store := auth.NewSQLiteLocalStore(rt.DB.SQLite.DB)
		localProvider := auth.NewLocalAuthProvider(store)

		// Ensure bootstrap admin exists
		if err := localProvider.EnsureBootstrapAdmin(ctx); err != nil {
			return fmt.Errorf("bootstrap admin failed: %w", err)
		}

		rt.AuthProvider = localProvider
		return nil

	case AuthProviderOIDC:
		baseURL := cfg.ExternalURL
		if baseURL == "" {
			baseURL = fmt.Sprintf("http://localhost%s", cfg.ListenAddr)
		}
		redirectURL := baseURL + "/api/v1/auth/callback"

		issuerURL := fmt.Sprintf("%s/realms/%s", cfg.Keycloak.URL, cfg.Keycloak.Realm)
		oidc, err := auth.NewOIDCProvider(ctx, issuerURL, cfg.Keycloak.ClientID, cfg.Keycloak.ClientSecret, redirectURL)
		if err != nil {
			return fmt.Errorf("OIDC provider setup failed: %w", err)
		}

		rt.AuthProvider = auth.NewOIDCAuthProvider(oidc)
		return nil

	default:
		return fmt.Errorf("unknown auth provider: %s", cfg.Providers.Auth)
	}
}

func initAuthzChecker(ctx context.Context, cfg *config.Config, rt *Runtime) error {
	switch cfg.Providers.Authz {
	case AuthzProviderLocal:
		// LOCAL mode: owner-all for the single user
		// userID will be determined at login time; use placeholder for now
		rt.AuthzChecker = rebac.NewLocalChecker("local-user")
		return nil

	case AuthzProviderSpiceDB:
		client, err := rebac.NewClient(cfg.SpiceDB.Endpoint, cfg.SpiceDB.Token, cfg.SpiceDB.Insecure)
		if err != nil {
			return fmt.Errorf("SpiceDB connection failed: %w", err)
		}
		rt.AuthzChecker = client
		return nil

	default:
		return fmt.Errorf("unknown authz provider: %s", cfg.Providers.Authz)
	}
}

func runSQLiteMigrations(ctx context.Context, db *sql.DB) error {
	migrations := []string{
		`CREATE TABLE IF NOT EXISTS local_users (subject TEXT PRIMARY KEY, username TEXT UNIQUE, email TEXT, display_name TEXT, password_hash TEXT, password_must_change BOOLEAN DEFAULT FALSE, created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE IF NOT EXISTS workspaces (id TEXT PRIMARY KEY, owner_id TEXT, name TEXT, description TEXT, cost_center TEXT, created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE IF NOT EXISTS conversations (id TEXT PRIMARY KEY, owner_id TEXT, workspace_id TEXT, title TEXT, model_id TEXT, system_prompt TEXT, metadata TEXT, created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP, updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE IF NOT EXISTS messages (id TEXT PRIMARY KEY, conversation_id TEXT, parent_id TEXT, role TEXT, content TEXT, model_id TEXT, token_count INTEGER, tool_calls TEXT, created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP, deleted_at TIMESTAMP)`,
		`CREATE TABLE IF NOT EXISTS shares (id TEXT PRIMARY KEY, conversation_id TEXT, message_id TEXT, token TEXT UNIQUE, visibility TEXT, created_by TEXT, created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP, expires_at TIMESTAMP)`,
		`CREATE TABLE IF NOT EXISTS prompt_templates (id TEXT PRIMARY KEY, workspace_id TEXT, name TEXT, content TEXT, variables TEXT, tags TEXT, is_enabled BOOLEAN, version INTEGER, created_by TEXT, created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE IF NOT EXISTS model_providers (id TEXT PRIMARY KEY, name TEXT NOT NULL, type TEXT NOT NULL, endpoint_url TEXT DEFAULT '', vault_path TEXT DEFAULT '', is_enabled BOOLEAN DEFAULT TRUE, config TEXT, auth_method TEXT DEFAULT '', default_max_context_tokens INTEGER, created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE IF NOT EXISTS provider_models (id TEXT PRIMARY KEY, provider_id TEXT NOT NULL, model_id TEXT NOT NULL, display_name TEXT NOT NULL, is_enabled BOOLEAN DEFAULT TRUE, max_context_tokens INTEGER, cost_per_input_token REAL, cost_per_output_token REAL, created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP, FOREIGN KEY (provider_id) REFERENCES model_providers(id) ON DELETE CASCADE, UNIQUE(provider_id, model_id))`,
	}

	for _, migration := range migrations {
		if _, err := db.ExecContext(ctx, migration); err != nil {
			return fmt.Errorf("migration failed: %w", err)
		}
	}

	return nil
}
