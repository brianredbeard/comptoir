package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/redhat/chatplatform/internal/openaicompat"
	"github.com/redhat/chatplatform/internal/platform/aigateway"
	"github.com/redhat/chatplatform/internal/platform/config"
	"github.com/redhat/chatplatform/internal/platform/llm"
	"github.com/redhat/chatplatform/internal/platform/runtime"
	"github.com/redhat/chatplatform/internal/usage"
	"github.com/redhat/chatplatform/pkg/aigateway/policy"
	oaiproto "github.com/redhat/chatplatform/pkg/aigateway/protocol/openai"
	gwRouter "github.com/redhat/chatplatform/pkg/aigateway/router"
	gwRuntime "github.com/redhat/chatplatform/pkg/aigateway/runtime"
	"github.com/redhat/chatplatform/pkg/aigateway/telemetry"
)

// buildAIGatewayHandler constructs the OpenAI-compatible handler and the shared
// gateway runtime. It performs only construction (no route registration, no
// defer) so run() can hoist it out of the route closure and pass the handler to
// buildRouter (TM-027 prep). In LOCAL mode (no Postgres) it returns a handler
// backed by an empty runtime (Execute → 503) and a nil shared runtime.
func buildAIGatewayHandler(
	ctx context.Context,
	logger *slog.Logger,
	cfg *config.Config,
	rt *runtime.Runtime,
	providerRegistry *llm.ProviderRegistry,
	usageStore *usage.Store,
	guardrailStore *usage.GuardrailStore,
) (*openaicompat.Handler, *gwRuntime.Runtime) {
	if rt.DB.Pool == nil {
		// LOCAL mode: Postgres not available. Register routes but without a router —
		// causes Execute to return ErrNotConfigured (503).
		slog.Info("Registering OpenAI endpoints in LOCAL mode (will return 503)")
		return openaicompat.NewHandler(gwRuntime.New()), nil
	}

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

		// Full preflight pipeline. Authorization gates run first (cheap, and their
		// denials should win); the guardrail content stage runs last so it only
		// evaluates requests that are otherwise permitted.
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

	// Create response store for conversation chaining
	var openaiHandler *openaicompat.Handler
	responseStore, err := oaiproto.NewJSONLResponseStore("data/responses.jsonl", 24*time.Hour)
	if err != nil {
		slog.Error("failed to create response store", "error", err)
		slog.Warn("responses endpoint conversation chaining will be disabled")
		// Continue without store — basic responses work, chaining returns 400
		openaiHandler = openaicompat.NewHandler(gatewayRuntime,
			openaicompat.WithGatewayPolicy(gwReadOnlyPolicy),
			openaicompat.WithGatewayHeaders(headersEnabled)) // Phase 8B
	} else {
		openaiHandler = openaicompat.NewHandler(gatewayRuntime,
			openaicompat.WithResponseStore(responseStore),
			openaicompat.WithGatewayPolicy(gwReadOnlyPolicy),
			openaicompat.WithGatewayHeaders(headersEnabled)) // Phase 8B
	}

	return openaiHandler, gatewayRuntime
}
