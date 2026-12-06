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
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/authz"
	"github.com/redhat/chatplatform/internal/authz/routeauthz"
	"github.com/redhat/chatplatform/internal/chat"
	"github.com/redhat/chatplatform/internal/collab"
	"github.com/redhat/chatplatform/internal/documents"
	"github.com/redhat/chatplatform/internal/feedback"
	"github.com/redhat/chatplatform/internal/mcp"
	"github.com/redhat/chatplatform/internal/mcpctrl"
	"github.com/redhat/chatplatform/internal/openaicompat"
	"github.com/redhat/chatplatform/internal/platform/aigateway"
	"github.com/redhat/chatplatform/internal/platform/config"
	appCrypto "github.com/redhat/chatplatform/internal/platform/crypto"
	"github.com/redhat/chatplatform/internal/platform/db"
	"github.com/redhat/chatplatform/internal/platform/llm"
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
	oaiproto "github.com/redhat/chatplatform/pkg/aigateway/protocol/openai"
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

// enforceUnregistered decides whether the dispatcher denies routes with no policy
// entry. It fails closed (Phase 2b-4): only the exact value "log" selects the
// log-and-allow observation mode; unset, "deny", or any other value enforces deny.
func enforceUnregistered(mode string) bool {
	return mode != "log"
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
	//
	// The same master key seeds the enveloped keyring (TM-019) whose HKDF-derived
	// per-purpose keys encrypt sessions at rest. When the key is absent (dev), the
	// keyring is nil and the SessionCodec falls back to plaintext (dual-read).
	var sessionCodec *auth.SessionCodec
	if key, derr := hex.DecodeString(cfg.EncryptionKey); derr == nil && len(key) == 32 {
		vault.SetEncryptionKey(key)
		kr, kerr := appCrypto.LoadKeyring(appCrypto.KeyringConfig{
			Master:     key,
			MasterKid:  "m1",
			RequireKey: cfg.Mode != "dev",
		})
		if kerr != nil {
			return fmt.Errorf("load encryption keyring: %w", kerr)
		}
		sessionCodec = auth.NewSessionCodec(kr)
	} else {
		sessionCodec = auth.NewSessionCodec(nil)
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

	// Infrastructure middleware chain. It is applied AROUND the authorization
	// dispatcher below (spec topology: infra → dispatcher → routed mux), NOT on
	// the routed mux itself, so that dispatcher-emitted denials (401/403/404)
	// still receive request IDs, client-IP resolution, access logs, panic
	// recovery, security headers, rate limiting, telemetry, and CORS. Order is
	// outermost-first (index 0 runs first).
	infra := []func(http.Handler) http.Handler{
		middleware.RequestID,
		// Trusted-proxy-aware client IP: only honors X-Forwarded-For/X-Real-IP when
		// the direct peer is an allowlisted proxy, otherwise uses RemoteAddr. With no
		// allowlist configured it never trusts these headers (fail closed). TM-012.
		trustedRealIP(trustedProxies),
		middleware.Logger,
		middleware.Recoverer,
		securityHeaders(cfg.CSP, nonDev),
	}
	// Per-IP rate limiting (after RealIP so the client IP is accurate).
	if cfg.RateLimitRPS > 0 {
		infra = append(infra, newIPRateLimiter(cfg.RateLimitRPS, cfg.RateLimitBurst).middleware)
	}
	// Cross-origin credentialed access is a dev-only convenience for the Vite
	// dev server. In standard/scaled deployments the SPA is same-origin; allowing
	// localhost origins with credentials there would trust any local process.
	corsOrigins := []string{}
	if cfg.Mode == "dev" {
		corsOrigins = []string{"http://localhost:3000", "http://127.0.0.1:3000"}
	}
	infra = append(infra, appOtel.HTTPMiddleware, cors.Handler(cors.Options{
		AllowedOrigins:   corsOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-Request-ID", "X-Chargeback-Tags"},
		ExposedHeaders:   gatewayExposedHeaders, // Phase 8B
		AllowCredentials: true,
		MaxAge:           300,
	}))

	// Prometheus metrics handler; buildRouter registers /metrics with TM-010 gating.
	metricsHandler := promhttp.Handler()

	// Extract providers from runtime
	sessions := rt.SessionStore

	// Wire the session codec so sessions.data is sealed at rest (TM-019).
	if ps, ok := sessions.(*auth.PostgresSessionStore); ok {
		ps.SetCodec(sessionCodec)
	}

	// Initialize stores based on DB provider
	var userStore *auth.UserStore
	var patStore *auth.PATStore
	var groupSync *auth.GroupSyncer
	var collabStoreForHook *collab.Store

	if rt.DB.Pool != nil {
		// Postgres mode (STANDARD/SCALED)
		userStore = auth.NewUserStore(rt.DB.Pool.Pool)
		patStore = auth.NewPATStore(rt.DB.Pool.Pool)
		// Wire the HMAC secret for fast PAT lookup (if available)
		if hmacSecret != "" {
			patStore = patStore.WithHMACSecret([]byte(hmacSecret))
			slog.Info("PAT HMAC indexing enabled", "secret_source", hmacSrc)
		}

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

	authHandler := auth.NewHandler(oidcProvider, sessions, userStore, groupSync, postLoginHook).WithProvider(rt.AuthProvider).WithChecker(rt.AuthzChecker)

	// Construct step-up store (postgres if available, else memory)
	var stepUpStore auth.StepUpStore
	if rt.DB.Pool != nil {
		psu := auth.NewPostgresStepUpStore(rt.DB.Pool.Pool)
		// Same codec as the session store: Complete must read/re-write
		// sessions.data through the identical seal/open path (TM-019).
		psu.SetCodec(sessionCodec)
		stepUpStore = psu
	} else {
		// Memory mode requires *MemorySessionStore for freshness updates (fail closed)
		ms, ok := sessions.(*auth.MemorySessionStore)
		if !ok {
			return fmt.Errorf("step-up: memory mode requires *MemorySessionStore (got %T)", sessions)
		}
		stepUpStore = auth.NewMemoryStepUpStore(ms)
	}
	authHandler = authHandler.WithStepUpStore(stepUpStore).WithStepUpMaxAge(cfg.AdminStepUpMaxAge)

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
	if guardrailStore != nil {
		msgHandler = msgHandler.WithGuardrailEvaluator(aigateway.NewGuardrailStage(aigateway.NewGuardrailStoreAdapter(guardrailStore)))
	}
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

	// Build the AI-gateway handler + shared runtime up front. Construction is
	// hoisted out of the route closure so it can move into buildRouter later
	// (TM-027 prep); sharedGatewayRuntime is used by the agents engine below.
	openaiHandler, sharedGatewayRuntime := buildAIGatewayHandler(ctx, logger, cfg, rt, providerRegistry, usageStore, guardrailStore)

	// Bootstrap gateway resource tuples + reconcile platform-admin tuples BEFORE
	// starting the agent workers below, so a worker cannot claim queued work
	// before the required ReBAC relationships exist (which caused transient authz
	// failures on the first deploy after a schema change).
	if rt.AuthzChecker != nil && rt.DB.Pool != nil {
		if err := aigateway.EnsureGatewayTuples(ctx, rt.AuthzChecker, rt.DB.Pool.Pool, cfg.KnownTools); err != nil {
			slog.Error("failed to bootstrap gateway tuples — ReBAC authorization will fail or fail-open", "error", err)
		}
		// Reconcile platform-admin ReBAC tuples (group-derived + break-glass) so
		// admin authority has an authoritative ReBAC source (TM-004).
		if err := authz.EnsurePlatformAdmins(ctx, rt.AuthzChecker, cfg.BootstrapAdmins); err != nil {
			slog.Error("failed to reconcile platform admins — platform-admin authz may be incomplete", "error", err)
		}
	}

	// Agent execution engine + scheduler. Constructed here (not in the route
	// closure) so their Stop() defers bind run()'s lifetime. chi.Group runs the
	// route closure synchronously, so a defer inside it previously fired during
	// setup and stopped the engine immediately — background agent execution never
	// ran. Hoisting fixes that latent bug and lets the agents route block move
	// into buildRouter (TM-027).
	var agentHandler *agents.Handler
	if rt.DB.Pool != nil {
		agentStore := agents.NewStore(rt.DB.Pool.Pool)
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

		agentScheduler := agents.NewScheduler(agentStore, 60*time.Second)
		agentScheduler.Start(ctx)
		defer agentScheduler.Stop()

		agentHandler = agents.NewHandler(agentStore, rt.AuthzChecker).WithCancelNotifier(agentEngine)
	}

	// Remaining API handlers, constructed here so the route block only registers
	// routes (TM-027 buildRouter prep). Each stays nil when its capability/DB
	// precondition is unmet; the route block mounts it only when non-nil.
	var (
		mcpHandler          *mcpctrl.Handler
		docHandler          *documents.Handler
		adminUserStore      *admin.UserStore
		collabHandler       *collab.Handler
		promptHandler       *prompts.Handler
		feedbackHandler     *feedback.Handler
		adminHandler        *admin.Handler
		usageHandler        *usage.Handler
		profileHandler      *admin.ProfileHandler
		savedHandler        *saved.Handler
		agentDiscoveryStore *agents.Store
	)
	if rt.DB.Pool != nil {
		adminUserStore = admin.NewUserStore(rt.DB.Pool.Pool)
		agentDiscoveryStore = agents.NewStore(rt.DB.Pool.Pool)

		promptStore := prompts.NewStore(rt.DB.Pool.Pool)
		promptHandler = prompts.NewHandler(promptStore).WithChecker(rt.AuthzChecker)

		savedHandler = saved.NewHandler(saved.NewStore(rt.DB.Pool.Pool))

		voteStore := feedback.NewVoteStore(rt.DB.Pool.Pool)
		flagStore := feedback.NewFlagStore(rt.DB.Pool.Pool)
		feedbackHandler = feedback.NewHandler(voteStore).WithFlagStore(flagStore).WithChecker(rt.AuthzChecker).WithMessageStore(msgStore)
	}
	if capabilities.MCPGovernance && rt.DB.Pool != nil {
		mcpStore := mcpctrl.NewStore(rt.DB.Pool.Pool)
		mcpConfigStore := admin.NewConfigStore(rt.DB.Pool.Pool)
		mcpHandler = mcpctrl.NewHandler(mcpStore, rt.AuthzChecker).
			WithAllowedHosts(cfg.MCPAllowedHosts).
			WithConfigStore(mcpConfigStore)
	}
	if capabilities.Documents && rt.DB.Pool != nil {
		docStore := documents.NewStore(rt.DB.Pool.Pool)
		docHandler = documents.NewHandler(docStore, rt.AuthzChecker, ragClient)
	}
	if capabilities.Collaboration && rt.DB.Pool != nil {
		collabStore := collab.NewStore(rt.DB.Pool.Pool)
		collabHandler = collab.NewHandler(collabStore, rt.AuthzChecker, adminUserStore)
	}
	if rt.DB.Pool != nil && capabilities.Admin {
		providerStore := admin.NewProviderStore(rt.DB.Pool.Pool)
		modelStore := admin.NewModelStore(rt.DB.Pool.Pool)
		configStore := admin.NewConfigStore(rt.DB.Pool.Pool)
		wizardHandler := admin.NewWizardHandler(providerRegistry)
		adminHandler = admin.NewHandler(providerStore, modelStore, adminUserStore, auditStoreGlobal, configStore, wizardHandler, vaultClient)
		// Seed gateway ReBAC tuples on provider/model create so a runtime-added
		// provider is servable without a server restart.
		if rt.AuthzChecker != nil {
			adminHandler = adminHandler.WithGatewaySeeder(admin.GatewaySeederFunc(func(ctx context.Context) error {
				return aigateway.EnsureGatewayTuples(ctx, rt.AuthzChecker, rt.DB.Pool.Pool, cfg.KnownTools)
			}))
		}
		// Phase 8: Wire usage handler with ReBAC checker for scoped budget tuple seeding
		if rt.AuthzChecker != nil {
			usageHandler = usage.NewHandlerWithChecker(usageStore, rt.AuthzChecker)
		} else {
			usageHandler = usage.NewHandler(usageStore)
		}
		if guardrailStore != nil {
			usageHandler = usageHandler.WithGuardrailStore(guardrailStore)
		}
		if gatewayKeyStore != nil {
			usageHandler = usageHandler.WithGatewayKeyStore(gatewayKeyStore)
		}
		usageHandler = usageHandler.WithServiceAccountStore(auth.NewServiceAccountStore(rt.DB.Pool.Pool))

		profileHandler = admin.NewProfileHandler(adminUserStore)
	}

	// Assemble all API/public/SPA routes onto r (TM-027: single testable router).
	buildRouter(r, RouterDeps{
		Cfg:              cfg,
		Capabilities:     capabilities,
		AuditLogger:      auditLogger,
		AuthMiddleware:   authMiddleware,
		Runtime:          rt,
		ProviderRegistry: providerRegistry,
		RAGClient:        ragClient,
		MetricsHandler:   metricsHandler,
		MetricsToken:     metricsToken,
		NonDev:           nonDev,
		Auth:             authHandler,
		Chat:             chatHandler,
		Message:          msgHandler,
		Attach:           attHandler,
		PAT:              patHandler,
		OpenAI:           openaiHandler,
		MCP:              mcpHandler,
		Docs:             docHandler,
		Collab:           collabHandler,
		AdminUserStore:   adminUserStore,
		Agent:            agentHandler,
		Prompt:           promptHandler,
		Feedback:         feedbackHandler,
		Admin:            adminHandler,
		Profile:          profileHandler,
		Usage:            usageHandler,
		Sharing:          sharingHandler,
		Saved:            savedHandler,
		AgentDiscovery:   agentDiscoveryStore,
	})

	// Wrap the mux in the pre-handler authorization dispatcher (TM-027). The
	// dispatcher matches each request to its registered Policy and enforces it
	// BEFORE the handler runs: authentication, gateway-key confinement, scope,
	// platform-admin, and single-param ReBAC permission checks all fail closed.
	// CHATPLATFORM_AUTHZ_UNREGISTERED_ROUTE gates ONLY the missing-policy case:
	// an unregistered route is DENIED by default (fail closed, Phase 2b-4). Set the
	// value to exactly "log" to log-and-allow instead (the one-release observation
	// mode used during the 2b cutover); any other value — including unset or a typo
	// — enforces deny. The manifest test guarantees every mounted route has a
	// policy, so deny-by-default is a no-op for the correct surface.
	reg := buildRegistry()
	serverHandler := routeauthz.New(routeauthz.Config{
		Mux:                 r,
		Matcher:             r,
		Registry:            reg,
		AuthMiddleware:      authMiddleware,
		Checker:             rt.AuthzChecker,
		EnforceUnregistered: enforceUnregistered(os.Getenv("CHATPLATFORM_AUTHZ_UNREGISTERED_ROUTE")),
		Renderers: map[string]routeauthz.ErrorRenderer{
			"":       func(w http.ResponseWriter, status int, code, msg string) { api.WriteError(w, status, code, msg) },
			"openai": func(w http.ResponseWriter, status int, _, msg string) { oaiproto.WriteError(w, status, msg) },
		},
		AuthErrorWrappers: map[string]func(http.Handler) http.Handler{
			"openai": openaicompat.OpenAIErrorRewriterMiddleware,
		},
		Logger:       logger,
		StepUpMaxAge: cfg.AdminStepUpMaxAge,
		StepUpMinACR: cfg.AdminStepUpMinACR,
	})

	// Apply the infrastructure middleware AROUND the dispatcher (infra →
	// dispatcher → routed mux) so denials also get request IDs, security headers,
	// CORS, rate limiting, telemetry, access logs, and panic recovery. Applied in
	// reverse so infra[0] is the outermost wrapper (runs first).
	var rootHandler http.Handler = serverHandler
	for i := len(infra) - 1; i >= 0; i-- {
		rootHandler = infra[i](rootHandler)
	}

	// Start server
	srv := &http.Server{
		Addr:    cfg.ListenAddr,
		Handler: rootHandler,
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
