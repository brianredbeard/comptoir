package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/redhat/chatplatform/internal/admin"
	"github.com/redhat/chatplatform/internal/agents"
	"github.com/redhat/chatplatform/internal/assets"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/chat"
	"github.com/redhat/chatplatform/internal/collab"
	"github.com/redhat/chatplatform/internal/documents"
	"github.com/redhat/chatplatform/internal/feedback"
	"github.com/redhat/chatplatform/internal/mcpctrl"
	"github.com/redhat/chatplatform/internal/openaicompat"
	"github.com/redhat/chatplatform/internal/platform/config"
	"github.com/redhat/chatplatform/internal/platform/llm"
	"github.com/redhat/chatplatform/internal/platform/openapi"
	"github.com/redhat/chatplatform/internal/platform/provider"
	"github.com/redhat/chatplatform/internal/platform/runtime"
	"github.com/redhat/chatplatform/internal/prompts"
	appRebac "github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/internal/saved"
	"github.com/redhat/chatplatform/internal/sharing"
	"github.com/redhat/chatplatform/internal/uploads"
	"github.com/redhat/chatplatform/internal/usage"
	"github.com/redhat/chatplatform/pkg/api"
)

// RouterDeps carries the pre-built handlers and cross-cutting deps that
// buildRouter registers onto the mux. A nil handler means its capability/DB
// precondition was not met in run(); buildRouter mounts it only when non-nil.
// All service construction and lifecycle defers live in run() — buildRouter is
// pure route registration (TM-027, Component D).
type RouterDeps struct {
	Cfg            *config.Config
	Capabilities   runtime.Capabilities
	AuditLogger    *audit.Logger
	AuthMiddleware func(http.Handler) http.Handler

	// Observability + readiness deps (/healthz, /metrics, /readyz).
	Runtime          *runtime.Runtime
	ProviderRegistry *llm.ProviderRegistry
	RAGClient        *provider.RAGClient
	MetricsHandler   http.Handler // promhttp handler; /metrics mounts only when non-nil
	MetricsToken     string
	NonDev           bool

	Auth           *auth.Handler
	Chat           *chat.Handler
	Message        *chat.MessageHandler
	Attach         *chat.AttachmentHandler
	PAT            *auth.PATHandler
	OpenAI         *openaicompat.Handler
	MCP            *mcpctrl.Handler
	Docs           *documents.Handler
	Collab         *collab.Handler
	AdminUserStore *admin.UserStore
	Agent          *agents.Handler
	Prompt         *prompts.Handler
	Feedback       *feedback.Handler
	Admin          *admin.Handler
	Profile        *admin.ProfileHandler
	Usage          *usage.Handler
	Sharing        *sharing.Handler
	Saved          *saved.Handler
	AgentDiscovery *agents.Store
}

// buildRouter registers the API, public, and SPA routes onto r (which already
// carries the infrastructure middleware from run()) and returns it. It performs
// no service construction and owns no defer.
func buildRouter(r *chi.Mux, deps RouterDeps) *chi.Mux {
	// Re-bind deps to the local names the moved route block uses verbatim.
	cfg := deps.Cfg
	capabilities := deps.Capabilities
	auditLogger := deps.AuditLogger
	authHandler := deps.Auth
	chatHandler := deps.Chat
	msgHandler := deps.Message
	attHandler := deps.Attach
	patHandler := deps.PAT
	openaiHandler := deps.OpenAI
	mcpHandler := deps.MCP
	docHandler := deps.Docs
	collabHandler := deps.Collab
	adminUserStore := deps.AdminUserStore
	agentHandler := deps.Agent
	promptHandler := deps.Prompt
	feedbackHandler := deps.Feedback
	adminHandler := deps.Admin
	profileHandler := deps.Profile
	usageHandler := deps.Usage
	sharingHandler := deps.Sharing
	savedHandler := deps.Saved
	agentDiscoveryStore := deps.AgentDiscovery
	rt := deps.Runtime
	nonDev := deps.NonDev
	metricsToken := deps.MetricsToken
	metricsHandler := deps.MetricsHandler
	providerRegistry := deps.ProviderRegistry
	ragClient := deps.RAGClient

	// Health endpoints
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Prometheus metrics — gated to authorized/internal callers in non-dev modes
	// so runtime internals are not exposed to arbitrary external clients (TM-010).
	if metricsHandler != nil {
		r.Handle("/metrics", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if !observabilityAllowed(req, nonDev, metricsToken) {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			metricsHandler.ServeHTTP(w, req)
		}))
	}

	// Readiness probe. Unauthenticated/external callers get only the aggregate
	// readiness (so orchestrators still work) without leaking mode/providers/
	// capabilities/per-dependency status; authorized/internal callers get the
	// full report (TM-010).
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
			} else {
				ragStatus = "error"
			}
		}

		status := http.StatusOK
		if dbStatus != "ok" {
			status = http.StatusServiceUnavailable
		}

		if !observabilityAllowed(req, nonDev, metricsToken) {
			body := "ready"
			if status != http.StatusOK {
				body = "not ready"
			}
			api.WriteJSON(w, status, map[string]string{"status": body})
			return
		}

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
		if authHandler != nil {
			authHandler.RegisterRoutes(r)
			authHandler.RegisterStepUpRoutes(r)
		}

		// Protected routes (non-OpenAI). Authentication and gateway-key confinement
		// are now enforced by the pre-handler dispatcher (routeauthz) from the policy
		// table; the group remains only for structural grouping (TM-027).
		r.Group(func(r chi.Router) {
			if chatHandler != nil {
				chatHandler.RegisterRoutes(r)
			}
			if msgHandler != nil {
				msgHandler.RegisterMessageRoutes(r)
			}
			if attHandler != nil {
				attHandler.RegisterAttachmentRoutes(r)
			}
			if patHandler != nil {
				patHandler.RegisterPATRoutes(r)
			}
		})

		// OpenAI-compatible routes. Authentication, gateway-key allowance, and OpenAI
		// error shaping (ErrorStyle "openai") are enforced by the dispatcher via the
		// policy table + AuthErrorWrappers; the handler + shared runtime are built in
		// run() (see buildAIGatewayHandler); sharedGatewayRuntime (a run() local) is
		// used by the agents engine below to route user-initiated runs through
		// governance (N3).
		r.Group(func(r chi.Router) {
			if openaiHandler != nil {
				openaiHandler.RegisterRoutes(r)
			}
		})

		// Protected non-OpenAI resource routes. Authentication, gateway-key
		// confinement, and platform-admin gating are enforced by the dispatcher via
		// the policy table; handlers are pre-built in run() and mount only when
		// non-nil (TM-027).
		r.Group(func(r chi.Router) {
			if mcpHandler != nil {
				mcpHandler.RegisterRoutes(r)
			}
			if docHandler != nil {
				docHandler.RegisterRoutes(r)
			}
			if collabHandler != nil {
				collabHandler.RegisterRoutes(r, adminUserStore)
			}
			if agentHandler != nil {
				agentHandler.RegisterRoutes(r)
			}
			if promptHandler != nil {
				promptHandler.RegisterRoutes(r)
			}
			if feedbackHandler != nil {
				feedbackHandler.RegisterVoteRoutes(r)
			}
			if adminHandler != nil {
				adminHandler.RegisterRoutes(r)
				profileHandler.RegisterRoutes(r)
				usageHandler.RegisterRoutes(r)
				feedbackHandler.RegisterAdminRoutes(r)
			}
			if sharingHandler != nil {
				sharingHandler.RegisterRoutes(r)
				sharingHandler.RegisterAuthenticatedShareRoutes(r)
			}
			if savedHandler != nil {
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
	if agentDiscoveryStore != nil {
		r.Get("/.well-known/agent-card.json", agents.HandleAgentCardDiscovery(agentDiscoveryStore))
	}

	// Serve embedded React frontend for non-API paths
	r.Handle("/*", assets.Handler())

	return r
}
