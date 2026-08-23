package runtime

import (
	"context"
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

// DBConnection represents the Postgres connection
type DBConnection struct {
	Pool *db.Pool // Postgres connection
}

// Bootstrap constructs all runtime services from configuration
func Bootstrap(ctx context.Context, cfg *config.Config) (*Runtime, error) {
	// Validate mode
	if !IsValidMode(cfg.Mode) {
		return nil, fmt.Errorf("invalid mode %q: must be standard or scaled", cfg.Mode)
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

	default:
		return fmt.Errorf("unknown db provider: %s", cfg.Providers.DB)
	}
}

func initSessionStore(ctx context.Context, cfg *config.Config, rt *Runtime) error {
	switch cfg.Providers.Session {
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
	case AuthProviderOIDC:
		baseURL := cfg.ExternalURL
		if baseURL == "" {
			baseURL = fmt.Sprintf("http://localhost%s", cfg.ListenAddr)
		}
		redirectURL := baseURL + "/api/v1/auth/callback"

		issuerURL := fmt.Sprintf("%s/realms/%s", cfg.Keycloak.URL, cfg.Keycloak.Realm)
		oidc, err := auth.NewOIDCProvider(ctx, issuerURL, cfg.Keycloak.ClientID, cfg.Keycloak.ClientSecret, redirectURL, cfg.Keycloak.AcceptedAudiences)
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
