package openaicompat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/policy"
	"github.com/redhat/chatplatform/pkg/aigateway/runtime"
	"github.com/redhat/chatplatform/pkg/models"
	oaiproto "github.com/redhat/chatplatform/pkg/aigateway/protocol/openai"
)

func TestExtractPrincipal(t *testing.T) {
	userID := uuid.New()

	t.Run("extracts user principal", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/test", nil)
		ctx := auth.WithPrincipal(req.Context(), &auth.PrincipalContext{
			UserID:        &userID,
			PrincipalType: auth.PrincipalUser,
			AuthMethod:    auth.AuthMethodSession,
			Scopes:        []string{"chat:write"},
		})
		req = req.WithContext(ctx)

		principal, workspaceID, err := extractPrincipal(req)
		if err != nil {
			t.Fatalf("extractPrincipal: %v", err)
		}

		if principal.ID != userID {
			t.Errorf("Principal ID: got %s, want %s", principal.ID, userID)
		}
		if principal.SubjectType != core.SubjectTypeUser {
			t.Errorf("SubjectType: got %v, want user", principal.SubjectType)
		}
		if principal.AuthMethod != core.AuthMethodSession {
			t.Errorf("AuthMethod: got %v, want session", principal.AuthMethod)
		}
		if len(principal.Scopes) != 1 || principal.Scopes[0] != "chat:write" {
			t.Errorf("Scopes: got %v, want [chat:write]", principal.Scopes)
		}
		if workspaceID != nil {
			t.Errorf("WorkspaceID: got %v, want nil", workspaceID)
		}
	})

	t.Run("extracts workspace ID from header", func(t *testing.T) {
		wsID := uuid.New()
		req := httptest.NewRequest("POST", "/test", nil)
		req.Header.Set("X-Workspace-ID", wsID.String())
		ctx := auth.WithPrincipal(req.Context(), &auth.PrincipalContext{
			UserID:        &userID,
			PrincipalType: auth.PrincipalUser,
			AuthMethod:    auth.AuthMethodSession,
		})
		req = req.WithContext(ctx)

		_, workspaceID, err := extractPrincipal(req)
		if err != nil {
			t.Fatalf("extractPrincipal: %v", err)
		}

		if workspaceID == nil {
			t.Fatal("WorkspaceID: got nil, want UUID")
		}
		if *workspaceID != wsID {
			t.Errorf("WorkspaceID: got %s, want %s", *workspaceID, wsID)
		}
	})

	t.Run("returns error for invalid workspace ID", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/test", nil)
		req.Header.Set("X-Workspace-ID", "not-a-uuid")
		ctx := auth.WithPrincipal(req.Context(), &auth.PrincipalContext{
			UserID:        &userID,
			PrincipalType: auth.PrincipalUser,
		})
		req = req.WithContext(ctx)

		_, _, err := extractPrincipal(req)
		if err == nil {
			t.Fatal("expected error for invalid workspace ID, got nil")
		}
	})

	t.Run("returns error when no principal in context", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/test", nil)

		_, _, err := extractPrincipal(req)
		if err == nil {
			t.Fatal("expected error for missing principal, got nil")
		}
	})

	t.Run("returns error when principal has no ID", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/test", nil)
		ctx := auth.WithPrincipal(req.Context(), &auth.PrincipalContext{
			PrincipalType: auth.PrincipalUser,
		})
		req = req.WithContext(ctx)

		_, _, err := extractPrincipal(req)
		if err == nil {
			t.Fatal("expected error for principal with no ID, got nil")
		}
	})

	// Gateway keys are workspace-scoped. The request workspace must be bound to
	// the key's workspace, not taken from the client-supplied X-Workspace-ID.
	t.Run("gateway key forces its bound workspace when header omitted", func(t *testing.T) {
		keyWS := uuid.New()
		keyID := uuid.New()
		req := httptest.NewRequest("POST", "/test", nil)
		ctx := auth.WithPrincipal(req.Context(), &auth.PrincipalContext{
			UserID:                &userID,
			PrincipalType:         auth.PrincipalUser,
			AuthMethod:            auth.AuthMethodGatewayKey,
			GatewayKeyID:          &keyID,
			GatewayKeyWorkspaceID: &keyWS,
		})
		req = req.WithContext(ctx)

		_, workspaceID, err := extractPrincipal(req)
		if err != nil {
			t.Fatalf("extractPrincipal: %v", err)
		}
		if workspaceID == nil || *workspaceID != keyWS {
			t.Errorf("workspaceID: got %v, want key workspace %s (must not fall back to personal mode)", workspaceID, keyWS)
		}
	})

	t.Run("gateway key accepts matching X-Workspace-ID", func(t *testing.T) {
		keyWS := uuid.New()
		keyID := uuid.New()
		req := httptest.NewRequest("POST", "/test", nil)
		req.Header.Set("X-Workspace-ID", keyWS.String())
		ctx := auth.WithPrincipal(req.Context(), &auth.PrincipalContext{
			UserID:                &userID,
			PrincipalType:         auth.PrincipalUser,
			AuthMethod:            auth.AuthMethodGatewayKey,
			GatewayKeyID:          &keyID,
			GatewayKeyWorkspaceID: &keyWS,
		})
		req = req.WithContext(ctx)

		_, workspaceID, err := extractPrincipal(req)
		if err != nil {
			t.Fatalf("extractPrincipal: %v", err)
		}
		if workspaceID == nil || *workspaceID != keyWS {
			t.Errorf("workspaceID: got %v, want %s", workspaceID, keyWS)
		}
	})

	t.Run("gateway key rejects mismatched X-Workspace-ID", func(t *testing.T) {
		keyWS := uuid.New()
		otherWS := uuid.New()
		keyID := uuid.New()
		req := httptest.NewRequest("POST", "/test", nil)
		req.Header.Set("X-Workspace-ID", otherWS.String())
		ctx := auth.WithPrincipal(req.Context(), &auth.PrincipalContext{
			UserID:                &userID,
			PrincipalType:         auth.PrincipalUser,
			AuthMethod:            auth.AuthMethodGatewayKey,
			GatewayKeyID:          &keyID,
			GatewayKeyWorkspaceID: &keyWS,
		})
		req = req.WithContext(ctx)

		if _, _, err := extractPrincipal(req); err == nil {
			t.Fatal("expected error when X-Workspace-ID does not match the gateway key workspace")
		}
	})

	t.Run("gateway key with no bound workspace is rejected", func(t *testing.T) {
		keyID := uuid.New()
		req := httptest.NewRequest("POST", "/test", nil)
		ctx := auth.WithPrincipal(req.Context(), &auth.PrincipalContext{
			UserID:        &userID,
			PrincipalType: auth.PrincipalUser,
			AuthMethod:    auth.AuthMethodGatewayKey,
			GatewayKeyID:  &keyID,
			// GatewayKeyWorkspaceID intentionally nil
		})
		req = req.WithContext(ctx)

		if _, _, err := extractPrincipal(req); err == nil {
			t.Fatal("expected error for gateway key with no bound workspace")
		}
	})
}

// Mock runtime interfaces for handler tests

type mockRouter struct {
	decision  *runtime.RouteDecision
	fallbacks []runtime.RouteDecision // optional ordered fallback chain (empty for most tests)
	err       error
}

func (m *mockRouter) Route(_ context.Context, _ *core.RouteRequest) (*runtime.RoutePlan, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &runtime.RoutePlan{
		Primary:     *m.decision,
		Fallbacks:   m.fallbacks,
		RetryPolicy: runtime.NoRetryPolicy(),
	}, nil
}

type mockExecutor struct {
	completion *providers.ChatCompletion
	compErr    error
	chunks     []providers.ChatCompletionChunk
	streamErr  error
}

func (m *mockExecutor) Completion(_ context.Context, _ providers.CompletionParams) (*providers.ChatCompletion, error) {
	return m.completion, m.compErr
}

func (m *mockExecutor) CompletionStream(_ context.Context, _ providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	chunkCh := make(chan providers.ChatCompletionChunk, len(m.chunks))
	errCh := make(chan error, 1)

	for _, chunk := range m.chunks {
		chunkCh <- chunk
	}
	close(chunkCh)

	if m.streamErr != nil {
		errCh <- m.streamErr
	}
	close(errCh)

	return chunkCh, errCh
}

type mockBudgetChecker struct {
	pricingErr error
	budget     core.BudgetResult
	budgetErr  error
}

func (m *mockBudgetChecker) ValidatePricing(_ context.Context, _ string) error {
	return m.pricingErr
}

func (m *mockBudgetChecker) CheckBudget(_ context.Context, _ core.Principal) (core.BudgetResult, error) {
	return m.budget, m.budgetErr
}

func (m *mockBudgetChecker) CheckBudgetMulti(_ context.Context, _ core.Principal, _ core.GatewayContext) (core.BudgetResult, error) {
	return m.budget, m.budgetErr
}

type mockCatalog struct {
	models      []core.ModelInfo
	err         error
	modelDetail *core.ModelDetail
	getModelErr error
}

func (m *mockCatalog) ListModels(_ context.Context) ([]core.ModelInfo, error) {
	return m.models, m.err
}

func (m *mockCatalog) GetModel(_ context.Context, _ string) (*core.ModelDetail, error) {
	return m.modelDetail, m.getModelErr
}

type mockPolicyEvaluator struct {
	preflightErr  error
	postRouteErr  error
	capturedReq   *policy.Request
	capturedRoute *policy.RouteInfo
}

func (m *mockPolicyEvaluator) EvaluatePreflight(_ context.Context, req *policy.Request) error {
	if m.capturedReq != nil {
		*m.capturedReq = *req
	}
	return m.preflightErr
}

func (m *mockPolicyEvaluator) EvaluatePostRoute(_ context.Context, req *policy.Request, route *policy.RouteInfo) error {
	if m.capturedRoute != nil {
		*m.capturedRoute = *route
	}
	return m.postRouteErr
}

// Helper to create a real Runtime with mock interfaces
func newTestRuntime(router runtime.Router, budgetChecker runtime.BudgetChecker, catalog runtime.Catalog) *runtime.Runtime {
	return runtime.New(
		runtime.WithRouter(router),
		runtime.WithBudgetChecker(budgetChecker),
		runtime.WithCatalog(catalog),
	)
}

// Helper to add user and principal to request context
func withUserAndPrincipal(req *http.Request) *http.Request {
	userID := uuid.New()
	user := &models.User{ID: userID, Email: "test@example.com", DisplayName: "Test User"}
	principal := &auth.PrincipalContext{
		PrincipalType: auth.PrincipalUser,
		PrincipalID:   userID.String(),
		UserID:        &userID,
		AuthMethod:    auth.AuthMethodSession,
		Scopes:        nil,
	}
	ctx := auth.WithUser(req.Context(), user)
	ctx = auth.WithPrincipal(ctx, principal)
	return req.WithContext(ctx)
}

// Helper for service account principal
func withServiceAccountPrincipal(req *http.Request) *http.Request {
	saID := uuid.New()
	principal := &auth.PrincipalContext{
		PrincipalType:    auth.PrincipalServiceAccount,
		PrincipalID:      saID.String(),
		ServiceAccountID: &saID,
		AuthMethod:       auth.AuthMethodClientCredential,
		Scopes:           nil,
	}
	ctx := auth.WithPrincipal(req.Context(), principal)
	return req.WithContext(ctx)
}

func TestHandleChatCompletions_EmptyBody(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil)
	h := NewHandler(rt)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(""))
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestHandleChatCompletions_MissingModel(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil)
	h := NewHandler(rt)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleChatCompletions_MissingMessages(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil)
	h := NewHandler(rt)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model"}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleChatCompletions_Unauthenticated(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil)
	h := NewHandler(rt)

	// Apply a fake auth middleware that enforces auth
	fakeAuth := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Check if principal is present
			if auth.PrincipalFromContext(r.Context()) == nil {
				// Return internal format error (simulating auth middleware)
				writeInternalError(w, http.StatusUnauthorized, "UNAUTHORIZED", "no session or token")
				return
			}
			next.ServeHTTP(w, r)
		})
	}

	r := chi.NewRouter()
	r.Use(oaiproto.ErrorRewriterMiddleware) // FIRST - wraps auth errors
	r.Use(fakeAuth)                          // THEN - auth
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	// No withUserAndPrincipal() call - request is unauthenticated
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d: %s", w.Code, w.Body.String())
	}

	// Verify OpenAI error format (should be rewritten by middleware)
	var errResp oaiproto.Error
	if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
		t.Fatalf("failed to decode error response: %v", err)
	}

	if errResp.Error.Type != "authentication_error" {
		t.Errorf("expected type=authentication_error, got %q", errResp.Error.Type)
	}
}

func TestHandleChatCompletions_NonStreaming(t *testing.T) {
	executor := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:     "chatcmpl-123",
			Object: "chat.completion",
			Model:  "test-model",
			Choices: []providers.Choice{
				{Index: 0, Message: providers.Message{Role: "assistant", Content: "Hello!"}, FinishReason: "stop"},
			},
			Usage: &providers.Usage{PromptTokens: 5, CompletionTokens: 3, TotalTokens: 8},
		},
	}
	decision := &runtime.RouteDecision{
		Executor:      executor,
		ResolvedModel: "test-model",
		ProviderName:  "test-provider",
	}
	router := &mockRouter{decision: decision}
	rt := newTestRuntime(router, nil, nil)
	h := NewHandler(rt)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp providers.ChatCompletion
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Choices[0].Message.Content != "Hello!" {
		t.Errorf("expected 'Hello!', got %q", resp.Choices[0].Message.Content)
	}
}

func TestHandleChatCompletions_UnpricedModel(t *testing.T) {
	executor := &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}}
	decision := &runtime.RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}
	router := &mockRouter{decision: decision}
	budgetChecker := &mockBudgetChecker{
		pricingErr: fmt.Errorf("model not priced"),
	}
	rt := newTestRuntime(router, budgetChecker, nil)
	h := NewHandler(rt)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"unpriced/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusFailedDependency {
		t.Errorf("expected 424, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleChatCompletions_BudgetExceeded(t *testing.T) {
	executor := &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}}
	decision := &runtime.RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}
	router := &mockRouter{decision: decision}
	budgetChecker := &mockBudgetChecker{
		budget: core.BudgetResult{Exceeded: true},
	}
	rt := newTestRuntime(router, budgetChecker, nil)
	h := NewHandler(rt)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusPaymentRequired {
		t.Errorf("expected 402, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleChatCompletions_BudgetWarningHeader(t *testing.T) {
	executor := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:    "test-123",
			Model: "test-model",
			Usage: &providers.Usage{PromptTokens: 10, CompletionTokens: 5},
		},
	}
	decision := &runtime.RouteDecision{
		Executor:      executor,
		ResolvedModel: "test-model",
		ProviderName:  "test-provider",
	}
	budgetChecker := &mockBudgetChecker{
		budget: core.BudgetResult{Exceeded: false, Warning: "Approaching monthly budget limit (85% used)"},
	}
	router := &mockRouter{decision: decision}
	rt := newTestRuntime(router, budgetChecker, nil)
	h := NewHandler(rt)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	warning := w.Header().Get("X-Budget-Warning")
	if warning == "" {
		t.Error("expected X-Budget-Warning header, got none")
	}
	if !strings.Contains(warning, "85%") {
		t.Errorf("expected warning with 85%%, got %q", warning)
	}
}

func TestHandleChatCompletions_ProviderError(t *testing.T) {
	executor := &mockExecutor{
		compErr: fmt.Errorf("provider connection failed"),
	}
	decision := &runtime.RouteDecision{
		Executor:      executor,
		ResolvedModel: "test-model",
		ProviderName:  "test-provider",
	}
	router := &mockRouter{decision: decision}
	rt := newTestRuntime(router, nil, nil)
	h := NewHandler(rt)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadGateway {
		t.Errorf("expected 502, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleChatCompletions_NoRouterConfigured(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil) // No router
	h := NewHandler(rt)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503, got %d: %s", w.Code, w.Body.String())
	}

	// Verify message mentions mode requirement
	if !strings.Contains(w.Body.String(), "STANDARD or SCALED mode") {
		t.Errorf("expected message about mode requirement, got %q", w.Body.String())
	}
}

func TestHandleChatCompletions_Streaming(t *testing.T) {
	executor := &mockExecutor{
		chunks: []providers.ChatCompletionChunk{
			{
				ID:     "chatcmpl-123",
				Object: "chat.completion.chunk",
				Model:  "test-model",
				Choices: []providers.ChunkChoice{
					{Index: 0, Delta: providers.ChunkDelta{Role: "assistant", Content: "Hello"}, FinishReason: ""},
				},
			},
			{
				ID:     "chatcmpl-123",
				Object: "chat.completion.chunk",
				Model:  "test-model",
				Choices: []providers.ChunkChoice{
					{Index: 0, Delta: providers.ChunkDelta{Content: " world"}, FinishReason: ""},
				},
			},
			{
				ID:     "chatcmpl-123",
				Object: "chat.completion.chunk",
				Model:  "test-model",
				Choices: []providers.ChunkChoice{
					{Index: 0, Delta: providers.ChunkDelta{}, FinishReason: "stop"},
				},
				Usage: &providers.Usage{PromptTokens: 5, CompletionTokens: 3, TotalTokens: 8},
			},
		},
	}
	decision := &runtime.RouteDecision{
		Executor:      executor,
		ResolvedModel: "test-model",
		ProviderName:  "test-provider",
	}
	router := &mockRouter{decision: decision}
	rt := newTestRuntime(router, nil, nil)
	h := NewHandler(rt)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}],"stream":true,"stream_options":{"include_usage":true}}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify SSE headers
	if ct := w.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("expected Content-Type text/event-stream, got %q", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("expected Cache-Control no-cache, got %q", cc)
	}
	if conn := w.Header().Get("Connection"); conn != "keep-alive" {
		t.Errorf("expected Connection keep-alive, got %q", conn)
	}

	// Verify response body
	body = w.Body.String()
	lines := strings.Split(body, "\n")

	// Check for data: prefix on each chunk
	dataLineCount := 0
	for _, line := range lines {
		if strings.HasPrefix(line, "data: ") {
			dataLineCount++
			if strings.Contains(line, "data: [DONE]") {
				continue
			}
			// Verify it's valid JSON
			jsonStr := strings.TrimPrefix(line, "data: ")
			var chunk providers.ChatCompletionChunk
			if err := json.Unmarshal([]byte(jsonStr), &chunk); err != nil {
				t.Errorf("invalid JSON in data line: %q: %v", line, err)
			}
		}
	}

	if dataLineCount < 3 {
		t.Errorf("expected at least 3 data lines (chunks + usage + [DONE]), got %d", dataLineCount)
	}

	// Verify [DONE] terminator
	if !strings.Contains(body, "data: [DONE]") {
		t.Error("expected stream to end with data: [DONE]")
	}
}

func TestHandleChatCompletions_StreamError(t *testing.T) {
	executor := &mockExecutor{
		chunks: []providers.ChatCompletionChunk{
			{
				ID:     "chatcmpl-123",
				Object: "chat.completion.chunk",
				Model:  "test-model",
				Choices: []providers.ChunkChoice{
					{Index: 0, Delta: providers.ChunkDelta{Role: "assistant", Content: "Hello"}, FinishReason: ""},
				},
			},
		},
		streamErr: fmt.Errorf("stream interrupted"),
	}
	decision := &runtime.RouteDecision{
		Executor:      executor,
		ResolvedModel: "test-model",
		ProviderName:  "test-provider",
	}
	router := &mockRouter{decision: decision}
	rt := newTestRuntime(router, nil, nil)
	h := NewHandler(rt)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}],"stream":true}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify response body contains partial stream, error, and [DONE]
	body = w.Body.String()

	// Should have at least one chunk
	if !strings.Contains(body, "data: ") {
		t.Error("expected at least one data line")
	}

	// Should still end with [DONE]
	if !strings.Contains(body, "data: [DONE]") {
		t.Error("expected stream to end with data: [DONE] even after error")
	}

	// Should contain error message
	if !strings.Contains(body, "stream interrupted") || !strings.Contains(body, "error") {
		t.Error("expected error message in stream")
	}
}

func TestHandleChatCompletions_ServiceAccount(t *testing.T) {
	executor := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:    "test-123",
			Model: "test-model",
			Choices: []providers.Choice{
				{Message: providers.Message{Role: "assistant", Content: "Response"}},
			},
			Usage: &providers.Usage{PromptTokens: 10, CompletionTokens: 5},
		},
	}
	decision := &runtime.RouteDecision{
		Executor:      executor,
		ResolvedModel: "test-model",
		ProviderName:  "test-provider",
	}
	router := &mockRouter{decision: decision}
	rt := newTestRuntime(router, nil, nil)
	h := NewHandler(rt)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withServiceAccountPrincipal(req) // Service account, not user
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Service accounts should work for completions
	var resp providers.ChatCompletion
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
}

func TestHandleListModels(t *testing.T) {
	catalog := &mockCatalog{
		models: []core.ModelInfo{
			{ID: "gemini/models/gemini-2.5-flash", Name: "Gemini 2.5 Flash", Provider: "gemini"},
			{ID: "ramalama/tinyllama:latest", Name: "TinyLlama", Provider: "ramalama"},
		},
	}
	rt := newTestRuntime(nil, nil, catalog)
	h := NewHandler(rt)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	req := httptest.NewRequest(http.MethodGet, "/openai/v1/models", nil)
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	// Check object field
	if resp["object"] != "list" {
		t.Errorf("expected object=list, got %v", resp["object"])
	}

	// Check data array
	data, ok := resp["data"].([]interface{})
	if !ok {
		t.Fatalf("expected data to be array, got %T", resp["data"])
	}
	if len(data) != 2 {
		t.Errorf("expected 2 models, got %d", len(data))
	}

	// Check first model structure
	model0, ok := data[0].(map[string]interface{})
	if !ok {
		t.Fatalf("expected model to be map, got %T", data[0])
	}
	if model0["id"] != "gemini/models/gemini-2.5-flash" {
		t.Errorf("expected id=gemini/models/gemini-2.5-flash, got %v", model0["id"])
	}
	if model0["object"] != "model" {
		t.Errorf("expected object=model, got %v", model0["object"])
	}
	if model0["owned_by"] != "gemini" {
		t.Errorf("expected owned_by=gemini, got %v", model0["owned_by"])
	}
}

func TestHandleListModels_NilCatalog(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil) // No catalog
	h := NewHandler(rt)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	req := httptest.NewRequest(http.MethodGet, "/openai/v1/models", nil)
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	// Check data array is empty
	data, ok := resp["data"].([]interface{})
	if !ok {
		t.Fatalf("expected data to be array, got %T", resp["data"])
	}
	if len(data) != 0 {
		t.Errorf("expected empty array, got %d models", len(data))
	}
}

func TestHandleListModels_Unauthenticated(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil)
	h := NewHandler(rt)

	// Apply a fake auth middleware
	fakeAuth := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if auth.PrincipalFromContext(r.Context()) == nil {
				writeInternalError(w, http.StatusUnauthorized, "UNAUTHORIZED", "no session or token")
				return
			}
			next.ServeHTTP(w, r)
		})
	}

	r := chi.NewRouter()
	r.Use(oaiproto.ErrorRewriterMiddleware) // FIRST - wraps auth errors
	r.Use(fakeAuth)                          // THEN - auth
	h.RegisterRoutes(r)

	req := httptest.NewRequest(http.MethodGet, "/openai/v1/models", nil)
	// No withUserAndPrincipal() call - request is unauthenticated
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d: %s", w.Code, w.Body.String())
	}

	// Verify OpenAI error format
	var errResp oaiproto.Error
	if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
		t.Fatalf("failed to decode error response: %v", err)
	}

	if errResp.Error.Type != "authentication_error" {
		t.Errorf("expected type=authentication_error, got %q", errResp.Error.Type)
	}
}

func TestHandleChatCompletions_PrincipalConstruction(t *testing.T) {
	executor := &mockExecutor{
		completion: &providers.ChatCompletion{ID: "test"},
	}
	decision := &runtime.RouteDecision{
		Executor:      executor,
		ResolvedModel: "test-model",
		ProviderName:  "test-provider",
	}
	router := &mockRouter{decision: decision}

	// Use capturing policy evaluator to verify principal fields
	var capturedReq policy.Request
	policyCapture := &mockPolicyEvaluator{
		capturedReq: &capturedReq,
	}
	rt := runtime.New(
		runtime.WithRouter(router),
		runtime.WithPolicy(policyCapture),
	)
	h := NewHandler(rt)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	// Add principal context with PAT auth and scopes
	userID := uuid.New()
	principalCtx := &auth.PrincipalContext{
		PrincipalType: auth.PrincipalUser,
		PrincipalID:   userID.String(),
		UserID:        &userID,
		AuthMethod:    auth.AuthMethodPAT,
		Scopes:        []string{"chat:write", "chat:read"},
	}
	req = req.WithContext(auth.WithPrincipal(req.Context(), principalCtx))

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify principal was constructed correctly from auth context
	captured := capturedReq.Principal
	if captured.ID != userID {
		t.Errorf("expected ID %v, got %v", userID, captured.ID)
	}
	if captured.SubjectType != core.SubjectTypeUser {
		t.Errorf("expected SubjectTypeUser, got %v", captured.SubjectType)
	}
	if captured.AuthMethod != core.AuthMethodPAT {
		t.Errorf("expected AuthMethodPAT, got %v", captured.AuthMethod)
	}
	if len(captured.Scopes) != 2 {
		t.Errorf("expected 2 scopes, got %d", len(captured.Scopes))
	}
	if captured.Scopes[0] != "chat:write" || captured.Scopes[1] != "chat:read" {
		t.Errorf("expected scopes [chat:write, chat:read], got %v", captured.Scopes)
	}
}

// writeInternalError is a test helper that writes internal error format
func writeInternalError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}

// Test: X-Workspace-ID header parsed and passed to runtime
func TestHandleChatCompletions_WorkspaceIDHeader(t *testing.T) {
	workspaceID := uuid.New()

	executor := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:    "test-123",
			Model: "test-model",
		},
	}
	decision := &runtime.RouteDecision{
		Executor:      executor,
		ResolvedModel: "test-model",
		ProviderName:  "test",
	}

	// Mock policy evaluator to capture the workspace ID
	var capturedReq policy.Request
	mockPolicy := &mockPolicyEvaluator{
		capturedReq: &capturedReq,
	}

	rt := runtime.New(
		runtime.WithRouter(&mockRouter{decision: decision}),
		runtime.WithPolicy(mockPolicy),
	)
	h := NewHandler(rt)

	body := `{"model":"test-model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Workspace-ID", workspaceID.String())
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	h.HandleChatCompletions(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify workspace ID was passed to policy
	if capturedReq.WorkspaceID == nil {
		t.Fatal("expected workspaceID to be passed to policy, got nil")
	}
	if *capturedReq.WorkspaceID != workspaceID {
		t.Errorf("expected workspace ID %s, got %s", workspaceID, *capturedReq.WorkspaceID)
	}
}

// Test: Invalid X-Workspace-ID returns 400
func TestHandleChatCompletions_InvalidWorkspaceID(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil)
	h := NewHandler(rt)

	body := `{"model":"test-model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Workspace-ID", "not-a-uuid")
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	h.HandleChatCompletions(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for invalid workspace ID, got %d: %s", w.Code, w.Body.String())
	}

	// Check error message
	var resp map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &resp)
	if errorDetail, ok := resp["error"].(map[string]interface{}); ok {
		if msg, ok := errorDetail["message"].(string); ok {
			if !strings.Contains(msg, "UUID") {
				t.Errorf("expected UUID error message, got %q", msg)
			}
		}
	}
}

// Test: Missing X-Workspace-ID proceeds with nil workspace
func TestHandleChatCompletions_MissingWorkspaceIDProceeds(t *testing.T) {
	executor := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:    "test-123",
			Model: "test-model",
		},
	}
	decision := &runtime.RouteDecision{
		Executor:      executor,
		ResolvedModel: "test-model",
		ProviderName:  "test",
	}

	var capturedReq policy.Request
	mockPolicy := &mockPolicyEvaluator{
		capturedReq: &capturedReq,
	}

	rt := runtime.New(
		runtime.WithRouter(&mockRouter{decision: decision}),
		runtime.WithPolicy(mockPolicy),
	)
	h := NewHandler(rt)

	body := `{"model":"test-model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	// No X-Workspace-ID header
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	h.HandleChatCompletions(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify nil workspace ID was passed
	if capturedReq.WorkspaceID != nil {
		t.Errorf("expected nil workspaceID when header absent, got %s", *capturedReq.WorkspaceID)
	}
}

// Test: Policy denial returns 403
func TestHandleChatCompletions_PolicyDenialReturns403(t *testing.T) {
	policyErr := fmt.Errorf("model denied: %w", policy.ErrPolicyDenied)
	mockPolicy := &mockPolicyEvaluator{
		preflightErr: policyErr,
	}

	executor := &mockExecutor{
		completion: &providers.ChatCompletion{ID: "test"},
	}
	decision := &runtime.RouteDecision{
		Executor:      executor,
		ResolvedModel: "test",
		ProviderName:  "test",
	}

	rt := runtime.New(
		runtime.WithRouter(&mockRouter{decision: decision}),
		runtime.WithPolicy(mockPolicy),
	)
	h := NewHandler(rt)

	body := `{"model":"test-model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	h.HandleChatCompletions(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403 for policy denial, got %d: %s", w.Code, w.Body.String())
	}
}

// Test: HandleGetModel returns model detail for valid model
func TestHandleGetModel_Success(t *testing.T) {
	catalog := &mockCatalog{
		modelDetail: &core.ModelDetail{
			ID:           "gemini/models/gemini-2.5-flash",
			Name:         "Gemini 2.5 Flash",
			Provider:     "gemini",
			ProviderType: "gemini",
			Capabilities: core.Capabilities{
				SupportsTools:    true,
				MaxContextTokens: 1000000,
			},
			CreatedAt: 1234567890,
		},
	}

	rt := runtime.New(runtime.WithCatalog(catalog))
	h := NewHandler(rt)

	// Create router with real route path (under /openai/v1)
	r := chi.NewRouter()
	r.Route("/openai/v1", func(r chi.Router) {
		r.Get("/models/*", h.HandleGetModel)
	})

	req := httptest.NewRequest(http.MethodGet, "/openai/v1/models/gemini/models/gemini-2.5-flash", nil)
	userID := uuid.New()
	principal := &auth.PrincipalContext{
		PrincipalType: auth.PrincipalUser,
		PrincipalID:   userID.String(),
		UserID:        &userID,
		AuthMethod:    auth.AuthMethodSession,
	}
	req = req.WithContext(auth.WithPrincipal(req.Context(), principal))
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp oaiproto.ModelDetailResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}

	if resp.ID != "gemini/models/gemini-2.5-flash" {
		t.Errorf("expected gemini/models/gemini-2.5-flash, got %q", resp.ID)
	}
	if resp.Object != "model" {
		t.Errorf("expected object=model, got %q", resp.Object)
	}
	if resp.OwnedBy != "gemini" {
		t.Errorf("expected owned_by=gemini, got %q", resp.OwnedBy)
	}
	if !resp.Capabilities.SupportsTools {
		t.Error("expected SupportsTools=true")
	}
	if resp.Capabilities.MaxContextTokens != 1000000 {
		t.Errorf("expected 1000000, got %d", resp.Capabilities.MaxContextTokens)
	}
}

// Test: HandleGetModel returns 404 for nonexistent model
func TestHandleGetModel_NotFound(t *testing.T) {
	catalog := &mockCatalog{
		getModelErr: core.ErrModelNotFound,
	}

	rt := runtime.New(runtime.WithCatalog(catalog))
	h := NewHandler(rt)

	r := chi.NewRouter()
	r.Route("/openai/v1", func(r chi.Router) {
		r.Get("/models/*", h.HandleGetModel)
	})

	req := httptest.NewRequest(http.MethodGet, "/openai/v1/models/nonexistent/model", nil)
	userID := uuid.New()
	principal := &auth.PrincipalContext{
		PrincipalType: auth.PrincipalUser,
		PrincipalID:   userID.String(),
		UserID:        &userID,
		AuthMethod:    auth.AuthMethodSession,
	}
	req = req.WithContext(auth.WithPrincipal(req.Context(), principal))
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d: %s", w.Code, w.Body.String())
	}

	var errResp oaiproto.Error
	if err := json.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("failed to parse error response: %v", err)
	}

	if !strings.Contains(errResp.Error.Message, "not found") {
		t.Errorf("expected 'not found' in error message, got %q", errResp.Error.Message)
	}
}

// Test: HandleGetModel returns 400 for empty model ID
func TestHandleGetModel_EmptyID(t *testing.T) {
	rt := runtime.New(runtime.WithCatalog(&mockCatalog{}))
	h := NewHandler(rt)

	r := chi.NewRouter()
	r.Route("/openai/v1", func(r chi.Router) {
		r.Get("/models/*", h.HandleGetModel)
	})

	req := httptest.NewRequest(http.MethodGet, "/openai/v1/models/", nil)
	userID := uuid.New()
	principal := &auth.PrincipalContext{
		PrincipalType: auth.PrincipalUser,
		PrincipalID:   userID.String(),
		UserID:        &userID,
		AuthMethod:    auth.AuthMethodSession,
	}
	req = req.WithContext(auth.WithPrincipal(req.Context(), principal))
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for empty ID, got %d: %s", w.Code, w.Body.String())
	}
}

// Test: HandleGetModel handles model IDs with slashes correctly
func TestHandleGetModel_SlashInModelID(t *testing.T) {
	catalog := &mockCatalog{
		modelDetail: &core.ModelDetail{
			ID:           "gemini/models/gemini-2.5-flash",
			Name:         "Gemini 2.5 Flash",
			Provider:     "gemini",
			ProviderType: "gemini",
			Capabilities: core.Capabilities{
				SupportsTools:    false,
				MaxContextTokens: 1000000,
			},
			CreatedAt: 0,
		},
	}

	rt := runtime.New(runtime.WithCatalog(catalog))
	h := NewHandler(rt)

	r := chi.NewRouter()
	r.Route("/openai/v1", func(r chi.Router) {
		r.Get("/models/*", h.HandleGetModel)
	})

	// URL contains full OpenAI v1 path with model ID containing internal slashes
	req := httptest.NewRequest(http.MethodGet, "/openai/v1/models/gemini/models/gemini-2.5-flash", nil)
	userID := uuid.New()
	principal := &auth.PrincipalContext{
		PrincipalType: auth.PrincipalUser,
		PrincipalID:   userID.String(),
		UserID:        &userID,
		AuthMethod:    auth.AuthMethodSession,
	}
	req = req.WithContext(auth.WithPrincipal(req.Context(), principal))
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp oaiproto.ModelDetailResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}

	if resp.ID != "gemini/models/gemini-2.5-flash" {
		t.Errorf("expected full model ID with slashes, got %q", resp.ID)
	}
}

func TestHandleListModels_PolicyDenied(t *testing.T) {
	catalog := &mockCatalog{
		models: []core.ModelInfo{
			{ID: "test/model", Name: "Test", Provider: "test"},
		},
	}
	rt := newTestRuntime(nil, nil, catalog)

	// Policy evaluator that denies preflight
	denyPolicy := &mockPolicyEvaluator{preflightErr: policy.ErrPolicyDenied}
	h := NewHandler(rt, WithGatewayPolicy(denyPolicy))

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	req := httptest.NewRequest(http.MethodGet, "/openai/v1/models", nil)
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleGetModel_PolicyDenied(t *testing.T) {
	catalog := &mockCatalog{
		models: []core.ModelInfo{
			{ID: "test/model", Name: "Test", Provider: "test"},
		},
	}
	rt := newTestRuntime(nil, nil, catalog)

	// Policy evaluator that denies preflight
	denyPolicy := &mockPolicyEvaluator{preflightErr: policy.ErrPolicyDenied}
	h := NewHandler(rt, WithGatewayPolicy(denyPolicy))

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	req := httptest.NewRequest(http.MethodGet, "/openai/v1/models/test/model", nil)
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleListModels_PolicyCapturesEndpointID(t *testing.T) {
	catalog := &mockCatalog{
		models: []core.ModelInfo{
			{ID: "test/model", Name: "Test", Provider: "test"},
		},
	}
	rt := newTestRuntime(nil, nil, catalog)

	capturedReq := &policy.Request{}
	allowPolicy := &mockPolicyEvaluator{capturedReq: capturedReq}
	h := NewHandler(rt, WithGatewayPolicy(allowPolicy))

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	req := httptest.NewRequest(http.MethodGet, "/openai/v1/models", nil)
	req = withUserAndPrincipal(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify endpoint ID is EndpointModelList
	if capturedReq.GatewayContext.EndpointID == nil {
		t.Fatal("expected non-nil EndpointID in policy request")
	}
	if *capturedReq.GatewayContext.EndpointID != EndpointModelList {
		t.Errorf("expected EndpointModelList %s, got %s", EndpointModelList, *capturedReq.GatewayContext.EndpointID)
	}
}
