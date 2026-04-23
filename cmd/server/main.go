package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redhat/chatplatform/internal/admin"
	"github.com/redhat/chatplatform/internal/agents"
	"github.com/redhat/chatplatform/internal/assets"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/chat"
	"github.com/redhat/chatplatform/internal/collab"
	"github.com/redhat/chatplatform/internal/documents"
	"github.com/redhat/chatplatform/internal/mcpctrl"
	"github.com/redhat/chatplatform/internal/prompts"
	appRebac "github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/internal/sharing"
	"github.com/redhat/chatplatform/internal/feedback"
	"github.com/redhat/chatplatform/internal/saved"
	"github.com/redhat/chatplatform/internal/platform/config"
	"github.com/redhat/chatplatform/internal/platform/db"
	"github.com/redhat/chatplatform/internal/platform/openapi"
	appOtel "github.com/redhat/chatplatform/internal/platform/otel"
	"github.com/redhat/chatplatform/internal/platform/llm"
	"github.com/redhat/chatplatform/internal/platform/provider"
	"github.com/redhat/chatplatform/internal/platform/vault"
	"github.com/redhat/chatplatform/internal/uploads"
	"github.com/redhat/chatplatform/internal/usage"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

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

	// Set up OpenTelemetry
	shutdownTracer, err := appOtel.Setup(ctx, cfg.OTLP.Endpoint, "chatplatform-api")
	if err != nil {
		return fmt.Errorf("setting up OTLP: %w", err)
	}
	defer shutdownTracer(ctx)

	// Connect to PostgreSQL
	connStr := db.ConnString(
		cfg.DB.Host,
		strconv.Itoa(cfg.DB.Port),
		cfg.DB.Name,
		cfg.DB.User,
		cfg.DB.Password,
		cfg.DB.SSLMode,
	)

	pool, err := db.NewPool(ctx, connStr)
	if err != nil {
		return fmt.Errorf("connecting to database: %w", err)
	}
	defer pool.Close()

	// Run migrations
	migrationsPath := "internal/platform/db/migrations"
	if err := db.RunMigrations(connStr, migrationsPath); err != nil {
		slog.Warn("migrations failed (may be expected if already applied)", "error", err)
	}

	// Build router
	r := chi.NewRouter()

	// Middleware chain
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(appOtel.HTTPMiddleware)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"http://localhost:3000", "http://127.0.0.1:3000"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-Request-ID"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	// Health endpoints
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Prometheus metrics
	r.Handle("/metrics", promhttp.Handler())

	// Set up auth
	issuerURL := fmt.Sprintf("%s/realms/%s", cfg.Keycloak.URL, cfg.Keycloak.Realm)
	redirectURL := fmt.Sprintf("http://localhost%s/api/v1/auth/callback", cfg.ListenAddr)

	oidcProvider, err := auth.NewOIDCProvider(ctx, issuerURL, cfg.Keycloak.ClientID, cfg.Keycloak.ClientSecret, redirectURL)
	if err != nil {
		slog.Warn("OIDC provider setup failed (Keycloak may not be running)", "error", err)
	}

	// Set up ReBAC client (SpiceDB)
	var rebacClient *appRebac.Client
	rebacClient, err = appRebac.NewClient(cfg.SpiceDB.Endpoint, cfg.SpiceDB.Token, cfg.SpiceDB.Insecure)
	if err != nil {
		slog.Warn("SpiceDB connection failed (SpiceDB may not be running)", "error", err)
	}

	sessions := auth.NewSessionStore()
	userStore := auth.NewUserStore(pool.Pool)
	var groupSync *auth.GroupSyncer
	if rebacClient != nil {
		groupSync = auth.NewGroupSyncer(pool.Pool, rebacClient)
	}
	patStore := auth.NewPATStore(pool.Pool)

	// Post-login hook: auto-create personal workspace
	collabStoreForHook := collab.NewStore(pool.Pool)
	postLoginHook := func(ctx context.Context, userID uuid.UUID, displayName string) {
		existing, _ := collabStoreForHook.GetPersonalWorkspace(ctx, userID)
		if existing != nil {
			return // already has personal workspace
		}
		ws := &models.Workspace{
			Name:    displayName + "'s Workspace",
			OwnerID: userID,
		}
		if err := collabStoreForHook.Create(ctx, ws); err != nil {
			slog.Warn("auto-create personal workspace failed", "user_id", userID, "error", err)
			return
		}
		// Write owner relationship to SpiceDB
		if rebacClient != nil {
			rebacClient.WriteRelationships(ctx, []appRebac.RelationshipUpdate{
				{Operation: appRebac.RelationshipCreate, ResourceType: "workspace", ResourceID: ws.ID.String(), Relation: "owner", SubjectType: "user", SubjectID: userID.String()},
			})
		}
		slog.Info("personal workspace created", "user_id", userID, "workspace_id", ws.ID)
	}

	authHandler := auth.NewHandler(oidcProvider, sessions, userStore, groupSync, postLoginHook)
	patHandler := auth.NewPATHandler(patStore)
	authMiddleware := auth.Middleware(sessions, userStore, oidcProvider, patStore)

	// Set up Vault client (optional — falls back to encrypted DB)
	vaultClient, err := vault.NewClient(cfg.Vault.Addr, cfg.Vault.Token)
	if err != nil && cfg.Vault.Addr != "" {
		slog.Error("vault configured but unreachable (will use encrypted DB fallback)", "error", err, "addr", cfg.Vault.Addr)
	}
	if vaultClient != nil {
		defer vaultClient.Close()
	}

	// Set up audit logger
	auditStoreGlobal := audit.NewStore(pool.Pool)
	auditLogger := audit.NewLogger(auditStoreGlobal, 1000)
	defer auditLogger.Close()

	// Set up upload directory
	if err := uploads.EnsureDir(cfg.Upload.Dir); err != nil {
		return fmt.Errorf("creating upload directory: %w", err)
	}

	// Set up provider registry for chat (any-llm-go)
	providerRegistry := llm.NewRegistry(pool.Pool, vaultClient)

	// Set up RAG client (separate gRPC connection to Python sidecar)
	var ragClient *provider.RAGClient
	if cfg.RAG.Addr != "" {
		ragClient, err = provider.NewRAGClient(cfg.RAG.Addr)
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
		if err := pool.HealthCheck(req.Context()); err != nil {
			dbStatus = "error"
		}

		spicedbStatus := "ok"
		if rebacClient == nil {
			spicedbStatus = "unavailable"
		} else {
			_, err := rebacClient.ReadRelationships(req.Context(), appRebac.ReadRelationshipsRequest{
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

		api.WriteJSON(w, status, map[string]interface{}{
			"status": map[string]string{
				"db":        dbStatus,
				"spicedb":   spicedbStatus,
				"providers": providersStatus,
				"rag":       ragStatus,
			},
		})
	})

	// Set up chat module
	chatStore := chat.NewStore(pool.Pool)
	msgStore := chat.NewMessageStore(pool.Pool)
	modelLister := chat.NewDBModelLister(pool.Pool)
	chatHandler := chat.NewHandler(chatStore, providerRegistry, rebacClient, modelLister)
	modelLimitStore := admin.NewModelStore(pool.Pool)
	attStore := chat.NewAttachmentStore(pool.Pool)
	usageStore := usage.NewStore(pool.Pool)
	msgHandler := chat.NewMessageHandler(msgStore, chatStore, providerRegistry, rebacClient, ragClient, modelLimitStore).WithAttachmentStore(attStore).WithUsageStore(usageStore)
	attHandler := chat.NewAttachmentHandler(attStore, rebacClient, cfg.Upload.Dir)
	if ragClient != nil {
		attHandler = attHandler.WithRAGClient(ragClient)
	}

	// Set up sharing module
	sharingStore := sharing.NewStore(pool.Pool)
	sharingHandler := sharing.NewHandler(sharingStore, rebacClient).WithStores(chatStore, msgStore)

	// API routes
	r.Route("/api/v1", func(r chi.Router) {
		// Audit middleware — injects logger into context for all API routes
		r.Use(audit.Middleware(auditLogger))

		// OpenAPI spec
		r.Get("/openapi.json", openapi.Handler())

		// Public auth routes
		authHandler.RegisterRoutes(r)

		// Protected routes
		r.Group(func(r chi.Router) {
			r.Use(authMiddleware)
			chatHandler.RegisterRoutes(r)
			msgHandler.RegisterMessageRoutes(r)
			attHandler.RegisterAttachmentRoutes(r)
			patHandler.RegisterPATRoutes(r)

			// MCP server management
			mcpStore := mcpctrl.NewStore(pool.Pool)
			mcpHandler := mcpctrl.NewHandler(mcpStore, rebacClient)
			mcpHandler.RegisterRoutes(r)

			// Documents
			docStore := documents.NewStore(pool.Pool)
			docHandler := documents.NewHandler(docStore, rebacClient, ragClient)
			docHandler.RegisterRoutes(r)

			// User store (needed by workspace member search)
			adminUserStore := admin.NewUserStore(pool.Pool)

			// Workspaces
			collabStore := collab.NewStore(pool.Pool)
			collabHandler := collab.NewHandler(collabStore, rebacClient, adminUserStore)
			collabHandler.RegisterRoutes(r, adminUserStore)

			// Agents (blueprints + installs)
			agentStore := agents.NewStore(pool.Pool)
			agentHandler := agents.NewHandler(agentStore, rebacClient)
			agentHandler.RegisterRoutes(r)

			// Prompts
			promptStore := prompts.NewStore(pool.Pool)
			promptHandler := prompts.NewHandler(promptStore)
			promptHandler.RegisterRoutes(r)

			// Feedback endpoints (votes and flags)
			voteStore := feedback.NewVoteStore(pool.Pool)
			flagStore := feedback.NewFlagStore(pool.Pool)
			feedbackHandler := feedback.NewHandler(voteStore).WithFlagStore(flagStore)
			feedbackHandler.RegisterVoteRoutes(r)

			// Admin and usage handlers
			providerStore := admin.NewProviderStore(pool.Pool)
			modelStore := admin.NewModelStore(pool.Pool)
			configStore := admin.NewConfigStore(pool.Pool)
			wizardHandler := admin.NewWizardHandler(providerRegistry)
			adminHandler := admin.NewHandler(providerStore, modelStore, adminUserStore, auditStoreGlobal, configStore, wizardHandler, vaultClient)
			usageHandler := usage.NewHandler(usageStore)

			// Admin endpoints (delegate to original pattern)
			adminHandler.RegisterRoutes(r)

			// Profile endpoints (self + admin cost center updates)
			profileHandler := admin.NewProfileHandler(adminUserStore)
			profileHandler.RegisterRoutes(r)

			// Usage analytics (inside /admin group)
			usageHandler.RegisterRoutes(r)

			// Moderation routes
			feedbackHandler.RegisterAdminRoutes(r)

			// Sharing endpoints
			sharingHandler.RegisterRoutes(r)
			sharingHandler.RegisterAuthenticatedShareRoutes(r)

			// Saved queries endpoints
			savedStore := saved.NewStore(pool.Pool)
			savedHandler := saved.NewHandler(savedStore)
			savedHandler.RegisterRoutes(r)
		})
	})

	// Public sharing routes BEFORE the SPA wildcard catch-all
	r.Get("/public/conversations/{token}", sharingHandler.HandlePublicView)

	// Serve uploaded files BEFORE the SPA wildcard catch-all
	r.Handle("/public/uploads/*", http.StripPrefix("/public/uploads", uploads.Handler(cfg.Upload.Dir)))

	// Serve embedded React frontend for non-API paths
	r.Handle("/*", assets.Handler())

	// Start server
	srv := &http.Server{
		Addr:    cfg.ListenAddr,
		Handler: r,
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
