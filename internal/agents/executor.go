package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/internal/admin"
	"github.com/redhat/chatplatform/internal/audit"
	mcpPkg "github.com/redhat/chatplatform/internal/mcp"
	"github.com/redhat/chatplatform/internal/mcpctrl"
	"github.com/redhat/chatplatform/internal/platform/llm"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	gwruntime "github.com/redhat/chatplatform/pkg/aigateway/runtime"
	gwtools "github.com/redhat/chatplatform/pkg/aigateway/tools"
	"github.com/redhat/chatplatform/pkg/models"
)

// Executor executes agent runs
type Executor interface {
	Execute(ctx context.Context, run *models.AgentRun, execCtx *ExecutionContext) error
}

// LLMExecutor executes runs using the multi-turn LLM tool loop
type LLMExecutor struct {
	mcpStore         *mcpctrl.Store
	sessionFactory   *mcpPkg.SessionFactory
	providerRegistry *llm.ProviderRegistry
	agentStore       *Store
	modelStore       *admin.ModelStore
	auditLogger      *audit.Logger
	checker          rebac.Checker
	// gatewayRuntime, when set, routes user-initiated agent completions through
	// the governed AI gateway (model authz, budgets, guardrails, usage). Nil
	// falls back to the direct provider path.
	gatewayRuntime *gwruntime.Runtime
}

// NewLLMExecutor creates a new LLM executor
func NewLLMExecutor(
	mcpStore *mcpctrl.Store,
	sessionFactory *mcpPkg.SessionFactory,
	providerRegistry *llm.ProviderRegistry,
	agentStore *Store,
	modelStore *admin.ModelStore,
	checker rebac.Checker,
	auditLogger *audit.Logger,
	gatewayRuntime *gwruntime.Runtime,
) *LLMExecutor {
	return &LLMExecutor{
		mcpStore:         mcpStore,
		sessionFactory:   sessionFactory,
		providerRegistry: providerRegistry,
		agentStore:       agentStore,
		modelStore:       modelStore,
		checker:          checker,
		auditLogger:      auditLogger,
		gatewayRuntime:   gatewayRuntime,
	}
}

// gatewayProvider adapts the governed aigateway runtime to providers.Provider so
// each tool-loop turn passes through model authorization, budgets, guardrails,
// and usage/telemetry accounting instead of calling a provider directly.
type gatewayProvider struct {
	rt          *gwruntime.Runtime
	principal   core.Principal
	workspaceID *uuid.UUID
	gatewayCtx  core.GatewayContext
}

// agentRunPrincipalID returns the identity that governs a run: the initiating
// user if present, otherwise the install's creator (so scheduled/headless runs
// are still authorized/budgeted through the gateway). Returns nil when neither
// is known, in which case the caller uses the direct provider path.
func agentRunPrincipalID(run *models.AgentRun, execCtx *ExecutionContext) *uuid.UUID {
	if run != nil && run.InitiatedBy != nil {
		return run.InitiatedBy
	}
	if execCtx != nil && execCtx.Install != nil && execCtx.Install.CreatedBy != nil {
		return execCtx.Install.CreatedBy
	}
	return nil
}

func (g *gatewayProvider) Name() string { return "aigateway" }

func (g *gatewayProvider) Completion(ctx context.Context, params providers.CompletionParams) (*providers.ChatCompletion, error) {
	toolIDs, _ := gwtools.ExtractToolIDsFromParams(params.Tools)
	res, err := g.rt.Execute(ctx, g.principal, g.workspaceID, params, g.gatewayCtx, toolIDs)
	if err != nil {
		return nil, err
	}
	return res.Response, nil
}

func (g *gatewayProvider) CompletionStream(ctx context.Context, params providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	toolIDs, _ := gwtools.ExtractToolIDsFromParams(params.Tools)
	res, err := g.rt.ExecuteStream(ctx, g.principal, g.workspaceID, params, g.gatewayCtx, toolIDs)
	if err != nil {
		chunks := make(chan providers.ChatCompletionChunk)
		close(chunks)
		errs := make(chan error, 1)
		errs <- err
		close(errs)
		return chunks, errs
	}
	return res.Chunks, res.Errors
}

// Execute runs the LLM tool loop for the given run
func (e *LLMExecutor) Execute(ctx context.Context, run *models.AgentRun, execCtx *ExecutionContext) error {
	// Resolve model
	modelID, err := e.resolveModel(ctx, execCtx)
	if err != nil {
		return fmt.Errorf("resolve model: %w", err)
	}

	// Select the completion path. Runs route through the governed gateway
	// (authz/budget/guardrails/usage) whenever a principal is available:
	// user-initiated runs use the initiator; scheduled/headless runs fall back
	// to the install's creator (a workspace member with authorization), so they
	// are governed too. Budget is workspace-scoped regardless of which member is
	// the principal. Runs with no resolvable principal, or deployments without a
	// gateway, use the direct provider path.
	principalID := agentRunPrincipalID(run, execCtx)
	var provider providers.Provider
	var resolvedModel string
	if e.gatewayRuntime != nil && principalID != nil {
		provider = &gatewayProvider{
			rt: e.gatewayRuntime,
			principal: core.Principal{
				ID:          *principalID,
				SubjectType: core.SubjectTypeUser,
				AuthMethod:  core.AuthMethodSession,
			},
			workspaceID: &run.WorkspaceID,
			gatewayCtx: core.GatewayContext{
				RequestMode: core.ModeWorkspaceScoped,
				WorkspaceID: &run.WorkspaceID,
			},
		}
		resolvedModel = modelID // the gateway resolves/routes from the full model ID
	} else {
		// Direct provider (registry returns the bare model name the provider expects).
		p, _, rm, perr := e.providerRegistry.GetProviderForModel(ctx, modelID)
		if perr != nil {
			return fmt.Errorf("get provider for model %s: %w", modelID, perr)
		}
		provider = p
		resolvedModel = rm
	}

	// Build prompt
	messages, err := e.buildPrompt(ctx, run, execCtx)
	if err != nil {
		return fmt.Errorf("build prompt: %w", err)
	}

	// Load tools
	mcpTools, toolRouting, err := e.mcpStore.GetToolsForConversation(ctx, "", &run.WorkspaceID)
	if err != nil {
		return fmt.Errorf("get tools for workspace: %w", err)
	}

	// Build serverDefs map
	serverDefs, err := e.buildServerDefs(ctx, toolRouting)
	if err != nil {
		return fmt.Errorf("build server defs: %w", err)
	}

	// Convert tools to provider format
	providerTools := e.convertTools(mcpTools)

	// Create event recorder
	recorder := NewRunEventRecorder()

	// Create session factory adapter
	factoryAdapter := &runSessionFactoryAdapter{factory: e.sessionFactory}

	// Determine initiating user for auth and audit
	// MCP tool authorization requires a user principal — the SpiceDB invoke permission
	// resolves through workspace->use_tools which requires user/service_account subjects.
	// If run.InitiatedBy is nil (scheduled/headless runs), the tool loop's SpiceDB check
	// will fail when a tool call is attempted, returning "Error: permission denied" as a
	// tool result. This allows non-tool runs in MCP-enabled workspaces to still work.
	userID := uuid.Nil
	if run.InitiatedBy != nil {
		userID = *run.InitiatedBy
	}

	// Create audit logger adapter
	var auditLog mcpPkg.AuditLogger
	if e.auditLogger != nil {
		auditLog = &auditLoggerAdapter{logger: e.auditLogger}
	}

	// Call tool loop with user-scoped auth
	// The initiating user is checked against mcp_server:invoke via the
	// workspace->use_tools SpiceDB chain (user must have tool_user on the workspace).
	loopParams := mcpPkg.StreamWithToolLoopParams{
		Provider: provider,
		Params: providers.CompletionParams{
			Model:    resolvedModel, // Use provider's bare model ID
			Messages: messages,
			Tools:    providerTools,
		},
		SSE:             recorder,
		SessionFactory:  factoryAdapter,
		ToolRouting:     toolRouting,
		ServerDefs:      serverDefs,
		UserAccessToken: "", // No user token for automated runs
		MaxIterations:   20,
		MaxToolTokens:   64000,
		Checker:         e.checker,
		UserID:          userID,
		AuditLog:        auditLog,
		SubjectType:     "user",
		SubjectID:       userID.String(),
	}

	content, model, usage, err := mcpPkg.StreamWithToolLoop(ctx, loopParams)

	// Handle post-execution state transitions
	return e.handlePostExecution(ctx, run, recorder, content, model, usage, err)
}

// resolveModel determines the model ID from install overrides → manifest → enabled models
func (e *LLMExecutor) resolveModel(ctx context.Context, execCtx *ExecutionContext) (string, error) {
	// 1. Check install overrides
	if len(execCtx.Install.Overrides) > 0 {
		var overrides models.InstallOverrides
		if err := json.Unmarshal(execCtx.Install.Overrides, &overrides); err == nil {
			if strings.Contains(overrides.ModelFamily, "/") {
				return overrides.ModelFamily, nil // Full model ID
			}
			// Family name — resolve to full ID below
			if overrides.ModelFamily != "" {
				return e.resolveModelFamily(ctx, overrides.ModelFamily)
			}
		}
	}

	// 2. Check manifest execution contract
	if execCtx.Manifest.ExecutionContract != nil && len(execCtx.Manifest.ExecutionContract.ModelFamilies) > 0 {
		family := execCtx.Manifest.ExecutionContract.ModelFamilies[0]
		if strings.Contains(family, "/") {
			return family, nil // Full model ID
		}
		return e.resolveModelFamily(ctx, family)
	}

	return "", fmt.Errorf("no model specified in install overrides or manifest execution contract")
}

// resolveModelFamily maps a family name (e.g., "openai") to a full model ID (e.g., "openai/gpt-4")
func (e *LLMExecutor) resolveModelFamily(ctx context.Context, family string) (string, error) {
	enabled, err := e.modelStore.ListEnabledModels(ctx)
	if err != nil {
		return "", fmt.Errorf("list enabled models: %w", err)
	}

	for _, m := range enabled {
		if m.ProviderName == family {
			return m.ProviderName + "/" + m.ModelID, nil
		}
	}

	return "", fmt.Errorf("no enabled model found for family %s", family)
}

// buildPrompt constructs the messages for the LLM
func (e *LLMExecutor) buildPrompt(ctx context.Context, run *models.AgentRun, execCtx *ExecutionContext) ([]providers.Message, error) {
	messages := []providers.Message{
		{
			Role:    "system",
			Content: execCtx.Manifest.Instructions,
		},
	}

	// For scheduled runs, include input params as user message if available
	if run.TriggerType == "schedule" && run.TriggerRef != nil {
		schedule, err := e.agentStore.GetSchedule(ctx, run.WorkspaceID, *run.TriggerRef)
		if err == nil && schedule != nil && len(schedule.InputParams) > 0 {
			var inputParams map[string]interface{}
			if err := json.Unmarshal(schedule.InputParams, &inputParams); err == nil {
				paramsJSON, _ := json.MarshalIndent(inputParams, "", "  ")
				messages = append(messages, providers.Message{
					Role:    "user",
					Content: "Input parameters:\n" + string(paramsJSON),
				})
			}
		}
	}

	// Ensure at least one user message exists — some providers (e.g., Gemini)
	// require user content and reject system-only prompts.
	hasUserMessage := false
	for _, m := range messages {
		if m.Role == "user" {
			hasUserMessage = true
			break
		}
	}
	if !hasUserMessage {
		messages = append(messages, providers.Message{
			Role:    "user",
			Content: "Execute the automation instructions above.",
		})
	}

	return messages, nil
}

// buildServerDefs creates the server definitions map required by the tool loop
func (e *LLMExecutor) buildServerDefs(ctx context.Context, toolRouting map[string]mcpctrl.ToolRouting) (map[uuid.UUID]interface{}, error) {
	serverDefs := make(map[uuid.UUID]interface{})
	seen := make(map[uuid.UUID]bool)

	for _, routing := range toolRouting {
		if seen[routing.ServerID] {
			continue
		}
		seen[routing.ServerID] = true

		serverDef, err := e.mcpStore.GetByID(ctx, routing.ServerID)
		if err != nil {
			return nil, fmt.Errorf("get server definition %s: %w", routing.ServerID, err)
		}
		if serverDef == nil {
			return nil, fmt.Errorf("server definition %s not found", routing.ServerID)
		}

		serverDefs[routing.ServerID] = serverDef
	}

	return serverDefs, nil
}

// convertTools converts mcpctrl.Tool to providers.Tool format
func (e *LLMExecutor) convertTools(mcpTools []mcpctrl.Tool) []providers.Tool {
	providerTools := make([]providers.Tool, len(mcpTools))
	for i, tool := range mcpTools {
		providerTools[i] = providers.Tool{
			Type: tool.Type,
			Function: providers.Function{
				Name:        tool.Function.Name,
				Description: tool.Function.Description,
				Parameters:  tool.Function.Parameters,
			},
		}
	}
	return providerTools
}

// handlePostExecution processes the result of the tool loop and transitions the run
func (e *LLMExecutor) handlePostExecution(
	ctx context.Context,
	run *models.AgentRun,
	recorder *RunEventRecorder,
	content, model string,
	usage *providers.Usage,
	loopErr error,
) error {
	// Check for cancellation first
	if errors.Is(ctx.Err(), context.Canceled) {
		// Run was cancelled externally — DB row is already cancelled
		// Best-effort flush events with background context
		bgCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		recorder.FlushTo(bgCtx, e.agentStore, run.WorkspaceID, run.ID)
		// Return nil — cancellation is expected, not an error
		return nil
	}

	// Handle timeout
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		bgCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		recorder.FlushTo(bgCtx, e.agentStore, run.WorkspaceID, run.ID)
		return e.agentStore.FailRun(bgCtx, run.WorkspaceID, run.ID, "execution timeout exceeded (5m0s)")
	}

	// Handle other errors
	if loopErr != nil {
		recorder.FlushTo(context.Background(), e.agentStore, run.WorkspaceID, run.ID)
		// Attempt to fail run — may return ErrInvalidState if concurrently cancelled
		err := e.agentStore.FailRun(ctx, run.WorkspaceID, run.ID, loopErr.Error())
		if errors.Is(err, ErrInvalidState) {
			// Row was concurrently cancelled — log and move on
			return nil
		}
		return err
	}

	// Success — count iterations BEFORE flushing (FlushTo clears the buffer)
	iterations := countToolIterations(recorder.Events())

	// Flush final events
	if err := recorder.FlushTo(ctx, e.agentStore, run.WorkspaceID, run.ID); err != nil {
		return fmt.Errorf("flush final events: %w", err)
	}

	// Build artifacts
	artifacts := map[string]interface{}{
		"content":    content,
		"model":      model,
		"iterations": iterations,
	}
	if usage != nil {
		artifacts["usage"] = map[string]interface{}{
			"prompt_tokens":     usage.PromptTokens,
			"completion_tokens": usage.CompletionTokens,
			"total_tokens":      usage.TotalTokens,
		}
	}

	artifactsJSON, err := json.Marshal(artifacts)
	if err != nil {
		return fmt.Errorf("marshal artifacts: %w", err)
	}

	return e.agentStore.CompleteRun(ctx, run.WorkspaceID, run.ID, artifactsJSON)
}

// countToolIterations counts the number of tool call events
func countToolIterations(events []models.RunEventEntry) int {
	count := 0
	for _, e := range events {
		if e.Status == "tool_call" {
			count++
		}
	}
	return count
}

// runSessionFactoryAdapter adapts mcp.SessionFactory to mcp.ToolLoopSessionFactory
type runSessionFactoryAdapter struct {
	factory *mcpPkg.SessionFactory
}

func (a *runSessionFactoryAdapter) CreateSession(ctx context.Context, serverDef interface{}, userAccessToken string) (mcpPkg.ToolLoopSession, error) {
	def, ok := serverDef.(*models.MCPServerDefinition)
	if !ok {
		return nil, fmt.Errorf("invalid server definition type: expected *models.MCPServerDefinition, got %T", serverDef)
	}
	adapter, err := a.factory.CreateSession(ctx, def, userAccessToken)
	if err != nil {
		return nil, err
	}
	return &runSessionWrapper{adapter: adapter}, nil
}

// runSessionWrapper wraps SessionAdapter to implement ToolLoopSession
type runSessionWrapper struct {
	adapter *mcpPkg.SessionAdapter
}

func (w *runSessionWrapper) CallTool(ctx context.Context, name string, args map[string]interface{}) (string, error) {
	return w.adapter.CallTool(ctx, name, args)
}

func (w *runSessionWrapper) Close() error {
	return w.adapter.Close()
}

// auditLoggerAdapter adapts audit.Logger to mcp.AuditLogger interface
type auditLoggerAdapter struct {
	logger *audit.Logger
}

func (a *auditLoggerAdapter) Log(ctx context.Context, event *mcpPkg.AuditEvent) {
	if a.logger == nil {
		return
	}
	// Convert mcp.AuditEvent to audit.Event
	var detailJSON json.RawMessage
	if event.Detail != nil {
		detailBytes, err := json.Marshal(event.Detail)
		if err == nil {
			detailJSON = detailBytes
		}
	}

	auditEvent := &audit.Event{
		Timestamp:    event.Timestamp,
		ActorID:      event.ActorID,
		ActorType:    event.ActorType,
		Action:       event.Action,
		ResourceType: event.ResourceType,
		ResourceID:   event.ResourceID,
		Detail:       detailJSON,
	}
	a.logger.Log(ctx, auditEvent)
}
