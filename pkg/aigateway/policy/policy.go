package policy

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// Request represents the policy evaluation context for a gateway request.
// Carries principal identity, model, workspace context, gateway execution context, tool identities,
// and content fields for guardrail inspection.
type Request struct {
	Principal      core.Principal      // authenticated actor
	Model          string              // requested model
	WorkspaceID    *uuid.UUID          // workspace context (nil when not provided)
	GatewayContext core.GatewayContext // gateway execution context (endpoint, mode, key binding)
	ToolIDs        []string            // normalized tool IDs from request (nil when no tools)

	// Content inspection fields (Phase 9: populated by runtime for GuardrailStage)
	UserMessages []string // extracted user message contents for guardrail content inspection
	MaxTokens    *int     // requested max_tokens for guardrail token limit checks (nil if not specified)
}

// RouteInfo contains routing resolution data for post-route policy evaluation.
// Deliberately separate from runtime.RouteDecision to avoid policy importing runtime.
type RouteInfo struct {
	ProviderName  string // provider name resolved by router
	ResolvedModel string // model ID as the provider sees it
	DeploymentID  string // deployment UUID string (from RouteDecision.DeploymentID)
}

// Stage defines a preflight policy stage that runs before routing.
type Stage interface {
	Name() string
	Evaluate(ctx context.Context, req *Request) error
}

// PostRouteStage defines a post-route policy stage that runs after routing.
type PostRouteStage interface {
	Name() string
	Evaluate(ctx context.Context, req *Request, route *RouteInfo) error
}

// Evaluator evaluates policy at two phases: preflight (before routing) and post-route (after routing).
type Evaluator interface {
	EvaluatePreflight(ctx context.Context, req *Request) error
	EvaluatePostRoute(ctx context.Context, req *Request, route *RouteInfo) error
}

// Pipeline orchestrates ordered policy stage evaluation.
// Runs preflight stages before routing and post-route stages after routing.
type Pipeline struct {
	preflight []Stage
	postRoute []PostRouteStage
}

// Option configures a Pipeline.
type Option func(*Pipeline)

// WithPreflightStages sets the preflight stages.
func WithPreflightStages(stages ...Stage) Option {
	return func(p *Pipeline) {
		p.preflight = stages
	}
}

// WithPostRouteStages sets the post-route stages.
func WithPostRouteStages(stages ...PostRouteStage) Option {
	return func(p *Pipeline) {
		p.postRoute = stages
	}
}

// NewPipeline creates a new policy pipeline with the given options.
func NewPipeline(opts ...Option) *Pipeline {
	p := &Pipeline{}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

// EvaluatePreflight runs preflight stages in order, short-circuiting on first error.
func (p *Pipeline) EvaluatePreflight(ctx context.Context, req *Request) error {
	for _, stage := range p.preflight {
		if err := stage.Evaluate(ctx, req); err != nil {
			return fmt.Errorf("policy stage %s: %w", stage.Name(), err)
		}
	}
	return nil
}

// EvaluatePostRoute runs post-route stages in order, short-circuiting on first error.
func (p *Pipeline) EvaluatePostRoute(ctx context.Context, req *Request, route *RouteInfo) error {
	for _, stage := range p.postRoute {
		if err := stage.Evaluate(ctx, req, route); err != nil {
			return fmt.Errorf("policy stage %s: %w", stage.Name(), err)
		}
	}
	return nil
}
