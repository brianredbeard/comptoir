package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redhat/chatplatform/internal/admin"
	"github.com/redhat/chatplatform/internal/agents"
	"github.com/redhat/chatplatform/internal/assets"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/authz"
	"github.com/redhat/chatplatform/internal/chat"
	"github.com/redhat/chatplatform/internal/collab"
	"github.com/redhat/chatplatform/internal/documents"
	"github.com/redhat/chatplatform/internal/feedback"
	"github.com/redhat/chatplatform/internal/mcp"
	"github.com/redhat/chatplatform/internal/mcpctrl"
	"github.com/redhat/chatplatform/internal/openaicompat"
	"github.com/redhat/chatplatform/internal/platform/aigateway"
	"github.com/redhat/chatplatform/internal/platform/config"
	"github.com/redhat/chatplatform/internal/platform/db"
	"github.com/redhat/chatplatform/internal/platform/llm"
	"github.com/redhat/chatplatform/internal/platform/openapi"
	appOtel "github.com/redhat/chatplatform/internal/platform/otel"
	"github.com/redhat/chatplatform/internal/platform/provider"
	"github.com/redhat/chatplatform/internal/platform/runtime"
	"github.com/redhat/chatplatform/internal/platform/vault"
	"github.com/redhat/chatplatform/internal/prompts"
	appRebac "github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/internal/saved"
	"github.com/redhat/chatplatform/internal/sharing"
	"github.com/redhat/chatplatform/internal/uploads"
	"github.com/redhat/chatplatform/internal/usage"
	"github.com/redhat/chatplatform/pkg/aigateway/policy"
	oaiproto "github.com/redhat/chatplatform/pkg/aigateway/protocol/openai"
	gwRouter "github.com/redhat/chatplatform/pkg/aigateway/router"
	gwRuntime "github.com/redhat/chatplatform/pkg/aigateway/runtime"
	"github.com/redhat/chatplatform/pkg/aigateway/telemetry"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// gatewayExposedHeaders is the set of X-Gateway-* routing metadata headers the
// server exposes to browsers via CORS (Phase 8B). Declared at package scope so
// it is testable without booting the server; must stay in sync with
// protocol/openai.SetGatewayHeaders.
var gatewayExposedHeaders = []string{
	"X-Gateway-Version",
	"X-Gateway-Provider",
	"X-Gateway-Deployment",
	"X-Gateway-Model",
	"X-Gateway-Retry-Count",
	"X-Gateway-Fallback",
	"X-Gateway-Degraded",
}

// gatewayMetricsRegisterer is the Prometheus registerer for gateway telemetry.
// It defaults to the global registry so aigateway_* series are exposed on the
// server's /metrics endpoint; declared at package scope (overridable) so the
// wiring is verifiable in tests without booting the server.
var gatewayMetricsRegisterer prometheus.Registerer = prometheus.DefaultRegisterer

// securityHeaders adds baseline hardening headers to every response. The CSP is
// configurable (config.DefaultCSP by default; empty disables it) since a
// too-strict policy can break the SPA — validate changes in a browser.
func securityHeaders(csp string, hstsAlways bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "no-referrer")
			if csp != "" {
				h.Set("Content-Security-Policy", csp)
			}
			// Emit HSTS unconditionally in non-dev modes (deployments are HTTPS);
			// otherwise only when the request is observed to be HTTPS. Relying on
			// the client-influenceable X-Forwarded-Proto alone would let a plain
			// HTTP request suppress HSTS (TM-026).
			if hstsAlways || r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
				h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	if err := run(logger); err != nil {
		slog.Error("server failed", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Load .env.dev if present — Overload ensures file values win over stale shell env vars.
	// In production, .env.dev won't exist and this is a silent no-op.
	_ = godotenv.Load(".env.dev")

	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	// Vault client (nil if CHATPLATFORM_VAULT_ADDR is unset). Created before the
	// security validation so the encryption key and gateway HMAC secret can be
	// sourced from Vault, with the env vars as a fallback (TM-008).
	vaultClient, err := vault.NewClient(cfg.Vault.Addr, cfg.Vault.Token)
	if err != nil && cfg.Vault.Addr != "" {
		slog.Error("vault configured but unreachable (will use env/DB fallback)", "error", err, "addr", cfg.Vault.Addr)
	}
	if vaultClient != nil {
		defer vaultClient.Close()
	}

	secretsPath := os.Getenv("CHATPLATFORM_VAULT_SECRETS_PATH")
	if secretsPath == "" {
		secretsPath = "secret/data/chatplatform/keys"
	}
	if encKeyHex, src := vault.ResolveSecret(vaultClient, secretsPath, "encryption_key", "CHATPLATFORM_ENCRYPTION_KEY"); encKeyHex != "" {
		cfg.EncryptionKey = encKeyHex
		slog.Info("encryption key resolved", "source", src)
	}
	hmacSecret, hmacSrc := vault.ResolveSecret(vaultClient, secretsPath, "gateway_hmac_secret", "GATEWAY_KEY_HMAC_SECRET")

	// Fail closed on insecure configuration in non-dev modes (TM-002/008).
	if err := cfg.ValidateSecurity(); err != nil {
		return fmt.Errorf("insecure configuration: %w", err)
	}

	// Install the validated encryption key for credential-at-rest crypto (TM-008).
	// In dev the key may be empty (validation is skipped); crypto then falls back
	// to the env var.
	if key, derr := hex.DecodeString(cfg.EncryptionKey); derr == nil && len(key) == 32 {
		vault.SetEncryptionKey(key)
	}

	// Force Secure cookies / unconditional HSTS outside dev mode (TM-026).
	nonDev := cfg.Mode != "dev"
	auth.SetSecureCookies(nonDev)

	// Parse the trusted-proxy allowlist for client-IP derivation (TM-012).
	trustedProxies, err := parseCIDRs(cfg.TrustedProxies)
	if err != nil {
		return fmt.Errorf("invalid CHATPLATFORM_TRUSTED_PROXIES: %w", err)
	}

	// Bearer token gating access to the observability surfaces (/metrics and the
	// detailed /readyz body) alongside the in-cluster-network fallback (TM-010).
	metricsToken := os.Getenv("CHATPLATFORM_METRICS_TOKEN")

	// Log runtime mode and providers
	slog.Info("runtime configuration",
		"mode", cfg.Mode,
		"auth_provider", cfg.Providers.Auth,
		"authz_provider", cfg.Providers.Authz,
		"session_provider", cfg.Providers.Session,
		"db_provider", cfg.Providers.DB,
		"rag_provider", cfg.Providers.RAG,
	)

	// Bootstrap runtime based on mode and providers
	rt, err := runtime.Bootstrap(ctx, cfg)
	if err != nil {
		return fmt.Errorf("runtime bootstrap failed: %w", err)
	}

	capabilities := rt.Capabilities
	slog.Info("runtime capabilities",
		"conversations", capabilities.Conversations,
		"collaboration", capabilities.Collaboration,
		"admin", capabilities.Admin,
		"documents", capabilities.Documents,
	)

	// Defer cleanup based on active providers
	if rt.DB.Pool != nil {
		defer rt.DB.Pool.Close()
	}

	// Run Postgres migrations if using Postgres
	if rt.DB.Pool != nil {
		connStr := db.ConnString(
			cfg.DB.Host,
			strconv.Itoa(cfg.DB.Port),
			cfg.DB.Name,
			cfg.DB.User,
			cfg.DB.Password,
			cfg.DB.SSLMode,
		)
		migrationsPath := "internal/platform/db/migrations"
		if err := db.RunMigrations(connStr, migrationsPath); err != nil {
			slog.Warn("postgres migrations failed (may be expected if already applied)", "error", err)
		}
	}

	// Set up OpenTelemetry
	shutdownTracer, err := appOtel.Setup(ctx, cfg.OTLP.Endpoint, "chatplatform-api")
	if err != nil {
		return fmt.Errorf("setting up OTLP: %w", err)
	}
	defer shutdownTracer(ctx)

	// Build router
	r := chi.NewRouter()

	// Middleware chain
	r.Use(middleware.RequestID)
	// Trusted-proxy-aware client IP: only honors X-Forwarded-For/X-Real-IP when
	// the direct peer is an allowlisted proxy, otherwise uses RemoteAddr. With no
	// allowlist configured it never trusts these headers (fail closed). TM-012.
	r.Use(trustedRealIP(trustedProxies))
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(securityHeaders(cfg.CSP, nonDev))
	// Per-IP rate limiting (after RealIP so the client IP is accurate).
	if cfg.RateLimitRPS > 0 {
		r.Use(newIPRateLimiter(cfg.RateLimitRPS, cfg.RateLimitBurst).middleware)
	}
	r.Use(appOtel.HTTPMiddleware)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"http://localhost:3000", "http://127.0.0.1:3000"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-Request-ID", "X-Chargeback-Tags"},
		ExposedHeaders:   gatewayExposedHeaders, // Phase 8B
		AllowCredentials: true,
		MaxAge:           300,
	}))

	// Health endpoints
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Prometheus metrics — gated to authorized/internal callers in non-dev modes
	// so runtime internals are not exposed to arbitrary external clients (TM-010).
	metricsHandler := promhttp.Handler()
	r.Handle("/metrics", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if !observabilityAllowed(req, nonDev, metricsToken) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		metricsHandler.ServeHTTP(w, req)
	}))

	// Extract providers from runtime
	sessions := rt.SessionStore

	// Initialize stores based on DB provider
	var userStore *auth.UserStore
	var patStore *auth.PATStore
	var groupSync *auth.GroupSyncer
	var collabStoreForHook *collab.Store

	if rt.DB.Pool != nil {
		// Postgres mode (STANDARD/SCALED)
		userStore = auth.NewUserStore(rt.DB.Pool.Pool)
		patStore = auth.NewPATStore(rt.DB.Pool.Pool)

		// Group sync only in STANDARD/SCALED with SpiceDB
		if spiceClient, ok := rt.AuthzChecker.(*appRebac.Client); ok {
			groupSync = auth.NewGroupSyncer(rt.DB.Pool.Pool, spiceClient)
		}

		collabStoreForHook = collab.NewStore(rt.DB.Pool.Pool)
	}

	// Post-login hook: auto-create personal workspace
	postLoginHook := func(ctx context.Context, userID uuid.UUID, displayName string) {
		if collabStoreForHook == nil {
			return
		}

		existing, _ := collabStoreForHook.GetPersonalWorkspace(ctx, userID)
		if existing != nil {
			return
		}

		ws := &models.Workspace{
			Name:    displayName + "'s Workspace",
			OwnerID: &userID,
		}
		if err := collabStoreForHook.Create(ctx, ws); err != nil {
			slog.Warn("auto-create personal workspace failed", "user_id", userID, "error", err)
			return
		}

		rt.AuthzChecker.WriteRelationships(ctx, []appRebac.RelationshipUpdate{
			{Operation: appRebac.RelationshipCreate, ResourceType: "workspace", ResourceID: ws.ID.String(), Relation: "owner", SubjectType: "user", SubjectID: userID.String()},
		})

		slog.Info("personal workspace created", "user_id", userID, "workspace_id", ws.ID)
	}

	// Build auth handler with runtime provider
	var oidcProvider *auth.OIDCProvider
	if oidcAuth, ok := rt.AuthProvider.(*auth.OIDCAuthProvider); ok {
		oidcProvider = oidcAuth.GetOIDC()
	}

	authHandler := auth.NewHandler(oidcProvider, sessions, userStore, groupSync, postLoginHook).WithProvider(rt.AuthProvider)

	var patHandler *auth.PATHandler
	if patStore != nil {
		patHandler = auth.NewPATHandler(patStore)
	}

	// STANDARD/SCALED-only services (require Postgres). The Vault client is set up
	// earlier during secret resolution (TM-008).
	var auditStoreGlobal *audit.Store
	var auditLogger *audit.Logger
	var providerRegistry *llm.ProviderRegistry

	if rt.DB.Pool != nil {
		// Set up audit logger
		auditStoreGlobal = audit.NewStore(rt.DB.Pool.Pool)
		auditLogger = audit.NewLogger(auditStoreGlobal, 1000)
		defer auditLogger.Close()

		// Set up provider registry
		providerRegistry = llm.NewRegistry(rt.DB.Pool.Pool, vaultClient, cfg.Mode, cfg.ProviderAllowedHosts)
	}

	if providerRegistry == nil {
		providerRegistry = llm.NewRegistry(nil, nil, cfg.Mode, cfg.ProviderAllowedHosts)
	}

	// Gateway key (gk_) auth — enabled only when an HMAC secret is configured and
	// a Postgres pool exists. Validation is HMAC-only (no Vault); key creation
	// additionally needs Vault. Without the secret, gk_ auth stays disabled and
	// gk_ bearer tokens fall through to the OIDC path (401).
	var gatewayKeyStore *auth.GatewayKeyStore
	if rt.DB.Pool != nil {
		if hmacSecret != "" {
			gatewayKeyStore = auth.NewGatewayKeyStore(rt.DB.Pool.Pool, vaultClient, []byte(hmacSecret))
			slog.Info("gateway key (gk_) auth enabled", "secret_source", hmacSrc)
		} else {
			slog.Warn("GATEWAY_KEY_HMAC_SECRET not set — gateway key (gk_) auth disabled")
		}
	}

	// Service-account registry: upsert an SA into the directory when it
	// authenticates (mirrors user upsert-on-login). Declared as the interface so
	// a nil pool yields a true nil (no nil-pointer-in-interface).
	var saStore auth.ServiceAccountUpserter
	if rt.DB.Pool != nil {
		saStore = auth.NewServiceAccountStore(rt.DB.Pool.Pool)
	}

	authMiddleware := auth.Middleware(sessions, userStore, rt.AuthProvider, patStore, saStore, gatewayKeyStore)

	// Set up upload directory
	if err := uploads.EnsureDir(cfg.Upload.Dir); err != nil {
		return fmt.Errorf("creating upload directory: %w", err)
	}

	// Set up RAG client (separate gRPC connection to Python sidecar)
	var ragClient *provider.RAGClient
	if cfg.RAG.Addr != "" {
		ragClient, err = provider.NewRAGClient(cfg.RAG.Addr, provider.RAGClientOptions{
			AuthToken:   cfg.RAG.AuthToken,
			TLSCAFile:   cfg.RAG.TLSCAFile,
			TLSCertFile: cfg.RAG.TLSCertFile,
			TLSKeyFile:  cfg.RAG.TLSKeyFile,
		})
		if err != nil {
			slog.Warn("RAG sidecar connection failed (RAG features disabled)", "error", err)
		}
		if ragClient != nil {
			defer ragClient.Close()
		}
	}

	// Register /readyz now that all components are initialized
	r.Get("/readyz", func(w http.ResponseWriter, req *http.Request) {
		dbStatus := "ok"
		if rt.DB.Pool != nil {
			if err := rt.DB.Pool.HealthCheck(req.Context()); err != nil {
				dbStatus = "error"
			}
		}

		spicedbStatus := "ok"
		if _, ok := rt.AuthzChecker.(*appRebac.Client); !ok {
			spicedbStatus = "unavailable"
		} else if spiceClient, ok := rt.AuthzChecker.(*appRebac.Client); ok {
			_, err := spiceClient.ReadRelationships(req.Context(), appRebac.ReadRelationshipsRequest{
				ResourceType: "conversation",
				ResourceID:   "health-check",
			})
			if err != nil {
				spicedbStatus = "error"
			}
		}

		providersStatus := "ok"
		if providerRegistry == nil {
			providersStatus = "unavailable"
		}

		ragStatus := "unavailable"
		if cfg.RAG.Addr != "" {
			if ragClient != nil && ragClient.IsHealthy() {
				ragStatus = "ok"
			} else if ragClient != nil {
				ragStatus = "error"
			} else {
				ragStatus = "error"
			}
		}

		status := http.StatusOK
		if dbStatus != "ok" {
			status = http.StatusServiceUnavailable
		}

		// Unauthenticated/external callers get only the aggregate readiness so the
		// probe still works for orchestrators without leaking mode, providers,
		// capabilities, or per-dependency status (TM-010). Authorized/internal
		// callers get the full report.
		if !observabilityAllowed(req, nonDev, metricsToken) {
			body := "ready"
			if status != http.StatusOK {
				body = "not ready"
			}
			api.WriteJSON(w, status, map[string]string{"status": body})
			return
		}

		// Report mode, providers, and capabilities
		healthReport := runtime.NewHealthReport(cfg.Mode, cfg.Providers)

		api.WriteJSON(w, status, map[string]interface{}{
			"mode":         healthReport.Mode,
			"providers":    healthReport.Providers,
			"capabilities": healthReport.Capabilities,
			"status": map[string]string{
				"db":        dbStatus,
				"spicedb":   spicedbStatus,
				"providers": providersStatus,
				"rag":       ragStatus,
			},
		})
	})

	// Set up chat module (requires database)
	var chatStore chat.ConversationStoreInterface
	var msgStoreIface chat.MessageStoreInterface
	var msgStore *chat.MessageStore
	var modelLister chat.ModelLister
	var modelLimitStore *admin.ModelStore
	var attStore *chat.AttachmentStore
	var usageStore *usage.Store
	var guardrailStore *usage.GuardrailStore

	if rt.DB.Pool != nil {
		// STANDARD/SCALED mode - use Postgres stores
		chatStore = chat.NewStore(rt.DB.Pool.Pool)
		pgMsgStore := chat.NewMessageStore(rt.DB.Pool.Pool)
		msgStore = pgMsgStore
		msgStoreIface = pgMsgStore
		modelLister = chat.NewDBModelLister(rt.DB.Pool.Pool)
		modelLimitStore = admin.NewModelStore(rt.DB.Pool.Pool)
		attStore = chat.NewAttachmentStore(rt.DB.Pool.Pool)
		usageStore = usage.NewStore(rt.DB.Pool.Pool)
		guardrailStore = usage.NewGuardrailStore(rt.DB.Pool.Pool)
	}

	chatHandler := chat.NewHandler(chatStore, providerRegistry, rt.AuthzChecker, modelLister)
	msgHandler := chat.NewMessageHandler(msgStoreIface, chatStore, providerRegistry, rt.AuthzChecker, ragClient, modelLimitStore).WithAttachmentStore(attStore).WithUsageStore(usageStore)
	attHandler := chat.NewAttachmentHandler(attStore, rt.AuthzChecker, cfg.Upload.Dir)
	if ragClient != nil {
		attHandler = attHandler.WithRAGClient(ragClient)
	}

	// Set up sharing module
	var sharingHandler *sharing.Handler
	if rt.DB.Pool != nil {
		sharingStore := sharing.NewStore(rt.DB.Pool.Pool)
		sharingHandler = sharing.NewHandler(sharingStore, rt.AuthzChecker).WithStores(chatStore, msgStore)
	}

	// API routes
	r.Route("/api/v1", func(r chi.Router) {
		// Audit middleware — injects logger into context for all API routes (STANDARD/SCALED only)
		if auditLogger != nil {
			r.Use(audit.Middleware(auditLogger))
		}

		// OpenAPI spec
		r.Get("/openapi.json", openapi.Handler())

		// Capabilities endpoint (public - frontend needs this before login)
		r.Get("/capabilities", runtime.NewCapabilitiesHandler(cfg.Mode, capabilities))

		// Public auth routes
		authHandler.RegisterRoutes(r)

		// Protected routes (non-OpenAI)
		r.Group(func(r chi.Router) {
			r.Use(authMiddleware)
			r.Use(auth.RejectGatewayKey) // gk_ keys are confined to /openai/v1
			chatHandler.RegisterRoutes(r)
			msgHandler.RegisterMessageRoutes(r)
			attHandler.RegisterAttachmentRoutes(r)
			if patHandler != nil {
				patHandler.RegisterPATRoutes(r)
			}
		})

		// Bootstrap gateway resource tuples (model, provider, model_deployment) for ReBAC authorization
		if rt.AuthzChecker != nil && rt.DB.Pool != nil {
			if err := aigateway.EnsureGatewayTuples(ctx, rt.AuthzChecker, rt.DB.Pool.Pool, cfg.KnownTools); err != nil {
				slog.Error("failed to bootstrap gateway tuples — ReBAC authorization will fail or fail-open", "error", err)
			}
		}

		// Reconcile platform-admin ReBAC tuples (group-derived + break-glass) so
		// admin authority has an authoritative ReBAC source (TM-004).
		if rt.AuthzChecker != nil && rt.DB.Pool != nil {
			if err := authz.EnsurePlatformAdmins(ctx, rt.AuthzChecker, rt.DB.Pool.Pool, cfg.BootstrapAdmins); err != nil {
				slog.Error("failed to reconcile platform admins — platform-admin authz may be incomplete", "error", err)
			}
		}

		// Shared with the agents engine group below so user-initiated agent runs
		// route through the same governed gateway (N3). Assigned inside the
		// OpenAI group, which chi executes synchronously before the agents group.
		var sharedGatewayRuntime *gwRuntime.Runtime

		// OpenAI-compatible routes with error rewriter BEFORE auth
		// This ensures auth errors are rewritten to OpenAI format
		r.Group(func(r chi.Router) {
			r.Use(openaicompat.OpenAIErrorRewriterMiddleware)
			r.Use(authMiddleware)
			if rt.DB.Pool != nil {
				// Phase 8: Read multi-scope budget feature flag (default: OFF)
				multiScopeBudgetEnabled := os.Getenv("BUDGET_MULTI_SCOPE_ENABLED") == "true"

				// Create runtime adapters
				var modelRouter gwRuntime.Router
				var gwBudgetChecker gwRuntime.BudgetChecker
				var gwUsageRecorder gwRuntime.UsageRecorder
				var gwCatalog gwRuntime.Catalog
				var healthTracker *gwRouter.HealthTracker
				if providerRegistry != nil && rt.DB.Pool != nil {
					deploymentSource := aigateway.NewDBDeploymentSource(rt.DB.Pool.Pool)
					executorFactory := aigateway.NewRegistryExecutorFactory(providerRegistry)
					var authFilter gwRouter.AuthorizationFilter
					if rt.AuthzChecker != nil {
						authFilter = aigateway.NewReBACSAuthFilter(rt.AuthzChecker, true) // strict: fail-closed on authz errors
					}
					// Create health tracker for operational routing
					healthTracker = gwRouter.NewHealthTracker(gwRouter.HealthConfig{
						DegradedThreshold:  2,
						UnhealthyThreshold: 5,
						CooldownDuration:   30 * time.Second,
						RecoveryThreshold:  2,
					})
					healthFilter := gwRouter.NewHealthFilter(healthTracker, true)

					// Collect router options
					routerOpts := []gwRouter.Option{
						gwRouter.WithDeploymentSource(deploymentSource),
						gwRouter.WithAuthorizationFilter(authFilter),
						gwRouter.WithExecutorFactory(executorFactory),
						gwRouter.WithHealthTracker(healthTracker),
						gwRouter.WithFilters(healthFilter),
						gwRouter.WithPreferenceResolver(gwRouter.NewStaticPreferenceResolver(gwRouter.PreferHealthFirst)),
					}

					// Phase 8: Add budget lookup for provider/deployment budget filtering (when enabled)
					if multiScopeBudgetEnabled && usageStore != nil {
						budgetLookup := aigateway.NewBudgetLookupAdapter(usageStore)
						routerOpts = append(routerOpts, gwRouter.WithBudgetLookup(budgetLookup))
					}

					modelRouter = gwRouter.New(routerOpts...)
				}
				// UsageAdapter is already set above in router construction block
				// This fallback handles cases where router construction is skipped
				if usageStore != nil && gwBudgetChecker == nil {
					adapter := aigateway.NewUsageAdapterWithOptions(
						usageStore,
						aigateway.WithMultiScopeBudgets(multiScopeBudgetEnabled),
					)
					gwBudgetChecker = adapter
					gwUsageRecorder = adapter
				}
				// Catalog adapter queries DB directly (pool-based)
				gwCatalog = aigateway.NewCatalogAdapter(rt.DB.Pool.Pool)

				// Build model resolver from catalog (optional — fallback to SplitModelID if unavailable)
				var resolverMgr gwRuntime.ModelResolver
				catalogAdapter := gwCatalog.(*aigateway.CatalogAdapter)
				resolverMgr, err := aigateway.NewResolverManager(ctx, catalogAdapter)
				if err != nil {
					slog.Warn("resolver initialization failed — using SplitModelID fallback", "error", err)
					resolverMgr = nil
				} else {
					// Start periodic resolver refresh (60s interval)
					go func() {
						ticker := time.NewTicker(60 * time.Second)
						defer ticker.Stop()
						for range ticker.C {
							if err := resolverMgr.(*aigateway.ResolverManager).Refresh(ctx); err != nil {
								slog.Warn("resolver refresh failed", "error", err)
							}
						}
					}()
				}

				// Create policy pipeline with ReBAC stages
				var gwPolicy policy.Evaluator
				if rt.AuthzChecker != nil {
					// Parse enforcement modes from config
					workspaceMode := aigateway.ParseEnforcementMode(cfg.WorkspaceEnforcementMode)
					toolMode := aigateway.ParseEnforcementMode(cfg.ToolEnforcementMode)

					// Full preflight pipeline. Authorization gates run first (cheap,
					// and their denials should win); the guardrail content stage runs
					// last so it only evaluates requests that are otherwise permitted.
					preflight := []policy.Stage{
						aigateway.NewGatewayEntryStage(rt.AuthzChecker),
						aigateway.NewWorkspaceInvokeStageWithMode(rt.AuthzChecker, workspaceMode),
						aigateway.NewBudgetAuthzStageWithMultiScope(rt.AuthzChecker, multiScopeBudgetEnabled),
						aigateway.NewModelUseStage(rt.AuthzChecker),
						aigateway.NewToolUseStageWithMode(rt.AuthzChecker, toolMode),
					}
					if guardrailStore != nil {
						preflight = append(preflight, aigateway.NewGuardrailStage(aigateway.NewGuardrailStoreAdapter(guardrailStore)))
					}
					gwPolicy = policy.NewPipeline(
						policy.WithPreflightStages(preflight...),
						policy.WithPostRouteStages(
							aigateway.NewProviderUseStage(rt.AuthzChecker),
							aigateway.NewDeploymentUseStage(rt.AuthzChecker), // Post-route audit/deny. Coexists with ReBACSAuthFilter (routing-time candidate pruning).
						),
					)
				} else {
					slog.Warn("SpiceDB not available — gateway policy evaluation disabled")
				}

				// Read-only endpoint policy — only GatewayEntryStage (no model/tool/budget context for catalog queries)
				var gwReadOnlyPolicy policy.Evaluator
				if rt.AuthzChecker != nil {
					gwReadOnlyPolicy = policy.NewPipeline(
						policy.WithPreflightStages(
							aigateway.NewGatewayEntryStage(rt.AuthzChecker),
						),
					)
				}

				// Phase 8B: Create telemetry adapter for routing metadata
				gatewayMetrics := telemetry.NewMetrics(gatewayMetricsRegisterer)
				telemetryAdapter := aigateway.NewTelemetryAdapter(gatewayMetrics, logger)

				// Read feature flag for gateway headers (default: OFF)
				headersEnabled := os.Getenv("GATEWAY_HEADERS_ENABLED") == "true"

				// Create gateway runtime
				runtimeOpts := []gwRuntime.Option{
					gwRuntime.WithRouter(modelRouter),
					gwRuntime.WithResolver(resolverMgr),
					gwRuntime.WithBudgetChecker(gwBudgetChecker),
					gwRuntime.WithUsageRecorder(gwUsageRecorder),
					gwRuntime.WithCatalog(gwCatalog),
					gwRuntime.WithPolicy(gwPolicy),
					gwRuntime.WithTelemetryRecorder(telemetryAdapter), // Phase 8B
				}
				// Wire health tracker as HealthReporter if router has one
				if healthTracker != nil {
					runtimeOpts = append(runtimeOpts, gwRuntime.WithHealthReporter(healthTracker))
				}
				gatewayRuntime := gwRuntime.New(runtimeOpts...)
				sharedGatewayRuntime = gatewayRuntime

				// Create response store for conversation chaining
				responseStore, err := oaiproto.NewJSONLResponseStore("data/responses.jsonl", 24*time.Hour)
				if err != nil {
					slog.Error("failed to create response store", "error", err)
					slog.Warn("responses endpoint conversation chaining will be disabled")
					// Continue without store — basic responses work, chaining returns 400
					openaiHandler := openaicompat.NewHandler(gatewayRuntime,
						openaicompat.WithGatewayPolicy(gwReadOnlyPolicy),
						openaicompat.WithGatewayHeaders(headersEnabled)) // Phase 8B
					openaiHandler.RegisterRoutes(r)
				} else {
					openaiHandler := openaicompat.NewHandler(gatewayRuntime,
						openaicompat.WithResponseStore(responseStore),
						openaicompat.WithGatewayPolicy(gwReadOnlyPolicy),
						openaicompat.WithGatewayHeaders(headersEnabled)) // Phase 8B
					openaiHandler.RegisterRoutes(r)
				}
			} else {
				// LOCAL mode: Postgres not available
				// Register routes but without router — causes Execute to return ErrNotConfigured (503)
				slog.Info("Registering OpenAI endpoints in LOCAL mode (will return 503)")
				openaiHandler := openaicompat.NewHandler(gwRuntime.New())
				openaiHandler.RegisterRoutes(r)
			}
		})

		// MCP server management (STANDARD/SCALED only) - protected routes
		r.Group(func(r chi.Router) {
			r.Use(authMiddleware)
			r.Use(auth.RejectGatewayKey) // gk_ keys are confined to /openai/v1
			if capabilities.MCPGovernance && rt.DB.Pool != nil {
				mcpStore := mcpctrl.NewStore(rt.DB.Pool.Pool)
				mcpConfigStore := admin.NewConfigStore(rt.DB.Pool.Pool)
				mcpHandler := mcpctrl.NewHandler(mcpStore, rt.AuthzChecker).
					WithAllowedHosts(cfg.MCPAllowedHosts).
					WithConfigStore(mcpConfigStore)
				mcpHandler.RegisterRoutes(r)
			}

			// Documents (STANDARD/SCALED only)
			if capabilities.Documents && rt.DB.Pool != nil {
				docStore := documents.NewStore(rt.DB.Pool.Pool)
				docHandler := documents.NewHandler(docStore, rt.AuthzChecker, ragClient)
				docHandler.RegisterRoutes(r)
			}

			// User store (needed by workspace member search and admin) - STANDARD/SCALED only
			var adminUserStore *admin.UserStore
			if rt.DB.Pool != nil {
				adminUserStore = admin.NewUserStore(rt.DB.Pool.Pool)
			}

			// Workspaces/Collaboration (STANDARD/SCALED only)
			if capabilities.Collaboration && rt.DB.Pool != nil {
				collabStore := collab.NewStore(rt.DB.Pool.Pool)
				collabHandler := collab.NewHandler(collabStore, rt.AuthzChecker, adminUserStore)
				collabHandler.RegisterRoutes(r, adminUserStore)
			}

			// Agents (blueprints + installs)
			if rt.DB.Pool != nil {
				agentStore := agents.NewStore(rt.DB.Pool.Pool)

				// Start execution engine (before handler so we can wire cancelNotifier)
				mcpStoreForEngine := mcpctrl.NewStore(rt.DB.Pool.Pool)
				mcpSessionFactory := mcp.NewSessionFactory(vaultClient, cfg.MCPAllowedHosts)
				modelStore := admin.NewModelStore(rt.DB.Pool.Pool)

				agentEngine := agents.NewEngine(agents.EngineConfig{
					Store:            agentStore,
					MCPStore:         mcpStoreForEngine,
					ProviderRegistry: providerRegistry,
					SessionFactory:   mcpSessionFactory,
					ModelStore:       modelStore,
					Checker:          rt.AuthzChecker,
					AuditLogger:      auditLogger,
					GatewayRuntime:   sharedGatewayRuntime, // route user-initiated agent runs through governance (N3)
					MaxWorkers:       5,
					PollInterval:     10 * time.Second,
					ClaimBatchSize:   5,
				})
				agentEngine.Start(ctx)
				defer agentEngine.Stop()

				// Create handler with engine as cancel notifier
				agentHandler := agents.NewHandler(agentStore, rt.AuthzChecker).
					WithCancelNotifier(agentEngine)
				agentHandler.RegisterRoutes(r)

				// Start background scheduler
				agentScheduler := agents.NewScheduler(agentStore, 60*time.Second)
				agentScheduler.Start(ctx)
				defer agentScheduler.Stop()
			}

			// Prompts (available in all modes)
			if rt.DB.Pool != nil {
				promptStore := prompts.NewStore(rt.DB.Pool.Pool)
				promptHandler := prompts.NewHandler(promptStore).WithChecker(rt.AuthzChecker)
				promptHandler.RegisterRoutes(r)
			}

			// Feedback endpoints (votes and flags) - STANDARD/SCALED only
			if rt.DB.Pool != nil {
				voteStore := feedback.NewVoteStore(rt.DB.Pool.Pool)
				flagStore := feedback.NewFlagStore(rt.DB.Pool.Pool)
				feedbackHandler := feedback.NewHandler(voteStore).WithFlagStore(flagStore)
				feedbackHandler.RegisterVoteRoutes(r)

				// Full admin (STANDARD/SCALED only)
				if capabilities.Admin {
					providerStore := admin.NewProviderStore(rt.DB.Pool.Pool)
					modelStore := admin.NewModelStore(rt.DB.Pool.Pool)
					configStore := admin.NewConfigStore(rt.DB.Pool.Pool)
					wizardHandler := admin.NewWizardHandler(providerRegistry)
					adminHandler := admin.NewHandler(providerStore, modelStore, adminUserStore, auditStoreGlobal, configStore, wizardHandler, vaultClient)
					// Seed gateway ReBAC tuples on provider/model create so a
					// runtime-added provider is servable without a server restart.
					if rt.AuthzChecker != nil && rt.DB.Pool != nil {
						adminHandler = adminHandler.WithGatewaySeeder(admin.GatewaySeederFunc(func(ctx context.Context) error {
							return aigateway.EnsureGatewayTuples(ctx, rt.AuthzChecker, rt.DB.Pool.Pool, cfg.KnownTools)
						}))
					}
					// Phase 8: Wire usage handler with ReBAC checker for scoped budget tuple seeding
					var usageHandler *usage.Handler
					if rt.AuthzChecker != nil {
						usageHandler = usage.NewHandlerWithChecker(usageStore, rt.AuthzChecker)
					} else {
						usageHandler = usage.NewHandler(usageStore)
					}
					// Enable guardrail CRUD (routes are unmounted while the store is nil).
					if guardrailStore != nil {
						usageHandler = usageHandler.WithGuardrailStore(guardrailStore)
					}
					// Enable gateway-key CRUD (routes are unmounted while the store is nil).
					if gatewayKeyStore != nil {
						usageHandler = usageHandler.WithGatewayKeyStore(gatewayKeyStore)
					}
					// Enable service-account-owned gateway keys (mint by clientID via the registry).
					if rt.DB.Pool != nil {
						usageHandler = usageHandler.WithServiceAccountStore(auth.NewServiceAccountStore(rt.DB.Pool.Pool))
					}

					adminHandler.RegisterRoutes(r)

					profileHandler := admin.NewProfileHandler(adminUserStore)
					profileHandler.RegisterRoutes(r)

					usageHandler.RegisterRoutes(r)
					feedbackHandler.RegisterAdminRoutes(r)
				}
			}

			// Sharing endpoints
			if sharingHandler != nil {
				sharingHandler.RegisterRoutes(r)
				sharingHandler.RegisterAuthenticatedShareRoutes(r)
			}

			// Saved queries endpoints (STANDARD/SCALED only)
			if rt.DB.Pool != nil {
				savedStore := saved.NewStore(rt.DB.Pool.Pool)
				savedHandler := saved.NewHandler(savedStore)
				savedHandler.RegisterRoutes(r)
			}
		})
	})

	// Public sharing routes BEFORE the SPA wildcard catch-all
	if sharingHandler != nil {
		r.Get("/public/conversations/{token}", sharingHandler.HandlePublicView)
	}

	// Serve uploaded files BEFORE the SPA wildcard catch-all
	r.Handle("/public/uploads/*", http.StripPrefix("/public/uploads", uploads.Handler(cfg.Upload.Dir)))

	// A2A Agent Card discovery (public, no auth required) - BEFORE SPA catch-all
	if rt.DB.Pool != nil {
		agentStoreForDiscovery := agents.NewStore(rt.DB.Pool.Pool)
		r.Get("/.well-known/agent-card.json", agents.HandleAgentCardDiscovery(agentStoreForDiscovery))
	}

	// Serve embedded React frontend for non-API paths
	r.Handle("/*", assets.Handler())

	// Start server
	srv := &http.Server{
		Addr:    cfg.ListenAddr,
		Handler: r,
		// ReadHeaderTimeout bounds slow-header (Slowloris) attacks; IdleTimeout
		// caps idle keep-alive connections. ReadTimeout/WriteTimeout are left
		// unset so large uploads and long-lived SSE streams are not truncated.
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20, // 1 MiB
	}

	// Graceful shutdown
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		sig := <-sigCh
		slog.Info("received shutdown signal", "signal", sig)

		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer shutdownCancel()

		if err := srv.Shutdown(shutdownCtx); err != nil {
			slog.Error("shutdown error", "error", err)
		}
	}()

	slog.Info("server starting", "addr", cfg.ListenAddr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("server error: %w", err)
	}

	slog.Info("server stopped")
	return nil
}
