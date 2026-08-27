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
	"github.com/redhat/chatplatform/internal/platform/openapi"
	"github.com/redhat/chatplatform/internal/platform/runtime"
	"github.com/redhat/chatplatform/internal/prompts"
	"github.com/redhat/chatplatform/internal/saved"
	"github.com/redhat/chatplatform/internal/sharing"
	"github.com/redhat/chatplatform/internal/uploads"
	"github.com/redhat/chatplatform/internal/usage"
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
	authMiddleware := deps.AuthMiddleware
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

		// OpenAI-compatible routes with error rewriter BEFORE auth so auth errors
		// are rewritten to OpenAI format. The handler + shared runtime are built in
		// run() (see buildAIGatewayHandler); sharedGatewayRuntime (a run() local) is
		// used by the agents engine below to route user-initiated runs through
		// governance (N3).
		r.Group(func(r chi.Router) {
			r.Use(openaicompat.OpenAIErrorRewriterMiddleware)
			r.Use(authMiddleware)
			openaiHandler.RegisterRoutes(r)
		})

		// Protected non-OpenAI resource routes (gateway keys confined to /openai/v1).
		// Handlers are pre-built in run(); each mounts only when non-nil.
		r.Group(func(r chi.Router) {
			r.Use(authMiddleware)
			r.Use(auth.RejectGatewayKey) // gk_ keys are confined to /openai/v1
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
