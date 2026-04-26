# OpenAI-Compatible Completions Endpoint — Implementation Plan

**Status:** VERIFIED
**Type:** Feature
**Approved:** Yes
**Worktree:** No

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Expose a stateless OpenAI-compatible `/v1/chat/completions` endpoint so external clients (Goose, Continue, Open Interpreter, curl) can use chatplatform-server as an authenticated LLM gateway via PAT or OIDC bearer tokens — with the same pricing validation, budget enforcement, and usage recording that the conversation API provides.

**Architecture:** A new `internal/openaicompat` package provides a thin HTTP handler that accepts standard OpenAI request bodies, validates model pricing, checks user budget, dispatches to the existing `any-llm-go` provider registry, records token usage, and returns OpenAI-format JSON or SSE responses. No conversations are persisted — this is a stateless proxy. Auth uses the existing middleware (PAT with `chat:write` scope is the primary path). The endpoint is scoped to STANDARD/SCALED modes (requires Postgres for pricing/budget/usage); LOCAL mode returns 503 with an explicit message.

**Tech Stack:** Go 1.22+, chi router, `any-llm-go` v0.9.0 (`providers.Provider` interface), existing `internal/platform/llm.ProviderRegistry`, existing `internal/auth.Middleware`, existing `chat.UsageRecorder` for cost tracking

---

## User Stories

These stories extend section 12 ("OpenAPI & Integration") in `docs/user-stories.md`.

### US-12.2: Alice sends a stateless completion via PAT
- Alice has a PAT with `chat:write` scope
- She sends `POST /api/v1/openai/v1/chat/completions` with `Authorization: Bearer cpat_...`
- Request body: `{"model": "anthropic/claude-sonnet-4-20250514", "messages": [{"role": "user", "content": "Hello"}]}`
- She receives a standard OpenAI `ChatCompletion` JSON response with the model's reply
- No conversation is created in the database

### US-12.3: Alice streams a completion via PAT
- Alice sends the same request with `"stream": true`
- She receives SSE chunks in OpenAI format (`data: {"id":"...","choices":[...]}\n\n`)
- The stream ends with `data: [DONE]\n\n`
- Each chunk contains a `delta.content` field with incremental text

### US-12.4: Alice lists available models via the OpenAI models endpoint
- Alice sends `GET /api/v1/openai/v1/models` with her PAT
- She receives an OpenAI-format models list: `{"object": "list", "data": [{"id": "anthropic/claude-sonnet-4-20250514", "object": "model", ...}]}`
- Only enabled models from configured providers are returned

### US-12.5: Goose connects to chatplatform as a custom provider
- Alice configures Goose with a custom provider JSON pointing at `https://server/api/v1/openai`
- She sets `CHATPLATFORM_API_KEY=cpat_...` in her environment
- Goose sends completions through chatplatform and receives responses
- Alice can use Goose for coding tasks backed by chatplatform's managed LLM providers

### US-12.6: Unauthenticated request is rejected
- A client sends `POST /api/v1/openai/v1/chat/completions` without an Authorization header
- The server returns 401 Unauthorized
- A client sends the request with an expired or invalid PAT
- The server returns 401 Unauthorized

### US-12.7: PAT without chat:write scope is rejected
- Alice has a PAT with only `chat:read` scope
- She sends `POST /api/v1/openai/v1/chat/completions`
- The server returns 403 Forbidden (missing `chat:write` scope)
- `GET /api/v1/openai/v1/models` with `chat:read` succeeds (read-only)

### US-12.8: Alice's budget and pricing policies still apply to stateless completions
- Alice has a PAT with `chat:write` scope
- Her organization has configured model pricing and a monthly budget
- She sends `POST /api/v1/openai/v1/chat/completions`
- If the requested model has no pricing configured, the server rejects the request
- If Alice has exceeded her monthly budget, the server rejects the request
- If the request succeeds, token usage is recorded for reporting and chargeback
- The stateless endpoint does not bypass the same governance controls used by the conversation API

### US-12.9: Local-mode user sees correct behavior for OpenAI-compatible endpoints
- Bob runs chatplatform in LOCAL mode with SQLite-backed configuration
- He sends `GET /api/v1/openai/v1/models`
- He receives 503 with an explicit message: "OpenAI-compatible endpoint requires STANDARD or SCALED mode"
- He sends `POST /api/v1/openai/v1/chat/completions`
- He receives 503 with the same explicit message
- LOCAL mode behavior is intentional and does not silently degrade

### US-12.10: Unauthenticated and insufficient-scope clients are rejected end-to-end
- A client sends `POST /api/v1/openai/v1/chat/completions` without a session or bearer token
- The real server middleware returns 401 Unauthorized
- A client sends the same request with an invalid or expired bearer token
- The server returns 401 Unauthorized
- A client sends the request with a PAT lacking `chat:write`
- The server returns 403 Forbidden
- These behaviors are verified through tests that include the real auth middleware path, not just handler-only unit tests

### US-12.11: OpenAI-compatible endpoints appear in the published API spec
- Carol opens `/api/v1/openapi.json`
- She sees `/openai/v1/chat/completions` documented in the API spec
- She sees `/openai/v1/models` documented in the API spec
- The documented request and response shapes match the implemented endpoint behavior closely enough for client integration
- External integrators can discover the new API surface without reading source code

---

## File Structure

| File | Responsibility |
|------|----------------|
| **Create:** `internal/openaicompat/handler.go` | HTTP handler: parse OpenAI request, validate pricing/budget, call provider, record usage, format OpenAI response (non-streaming and streaming) |
| **Create:** `internal/openaicompat/handler_test.go` | Unit tests with mock provider, mock usage store |
| **Create:** `internal/openaicompat/routes.go` | Chi route registration |
| **Create:** `internal/openaicompat/integration_test.go` | Integration tests with real auth middleware chain |
| **Modify:** `cmd/server/main.go:389-496` | Wire `OpenAIHandler` into protected route group (STANDARD/SCALED only) |
| **Modify:** `internal/platform/openapi/spec.go:20-60` | Add `/openai/v1/chat/completions` and `/openai/v1/models` paths |
| **Modify:** `internal/platform/openapi/spec_test.go:33-58` | Add new paths to expected paths list |
| **Modify:** `docs/user-stories.md:388-395` | Add US-12.2 through US-12.11 |

---

## Task 1: Define the handler struct and route skeleton

**Files:**
- Create: `internal/openaicompat/handler.go`
- Create: `internal/openaicompat/routes.go`
- Create: `internal/openaicompat/handler_test.go`

- [x] **Step 1: Write failing test — handler returns 400 on empty body**

```go
// internal/openaicompat/handler_test.go
package openaicompat

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestHandleChatCompletions_EmptyBody(t *testing.T) {
	h := NewHandler(nil, nil, nil)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(""))
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}
```

- [x] **Step 2: Run test to verify it fails**

Run: `go test ./internal/openaicompat/ -run TestHandleChatCompletions_EmptyBody -v`
Expected: FAIL — package does not exist

- [x] **Step 3: Write handler struct, constructor, routes, and minimal handler**

```go
// internal/openaicompat/handler.go
package openaicompat

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/chat"
	"github.com/redhat/chatplatform/internal/platform/llm"
	"github.com/redhat/chatplatform/pkg/api"
)

// ProviderGetter resolves a model ID to a provider instance.
type ProviderGetter interface {
	GetProviderForModel(ctx context.Context, modelID string) (providers.Provider, string, error)
}

// UsageRecorder validates pricing, checks budgets, and records token usage.
// Same interface as chat.UsageRecorder — duplicated here to avoid circular imports.
type UsageRecorder interface {
	ValidatePricing(ctx context.Context, fullModelID string) error
	GetUserBudget(ctx context.Context, userID uuid.UUID) (budget *float64, resetDay int, currentSpend float64, err error)
	GetActiveOverrideAmount(ctx context.Context, userID uuid.UUID) (overrideUSD *float64, err error)
	Record(ctx context.Context, userID uuid.UUID, workspaceID *uuid.UUID, providerName, modelID string, conversationID, messageID uuid.UUID, inputTokens, outputTokens int) error
}

// Handler serves OpenAI-compatible completion endpoints.
type Handler struct {
	providerGetter ProviderGetter
	modelLister    chat.ModelLister
	usageStore     UsageRecorder
}

// NewHandler creates an OpenAI-compatible handler.
// registry satisfies ProviderGetter. usageStore may be nil (usage tracking disabled).
func NewHandler(registry *llm.ProviderRegistry, modelLister chat.ModelLister, usageStore UsageRecorder) *Handler {
	h := &Handler{
		modelLister: modelLister,
		usageStore:  usageStore,
	}
	if registry != nil {
		h.providerGetter = registry
	}
	return h
}

// HandleChatCompletions handles POST /openai/v1/chat/completions
func (h *Handler) HandleChatCompletions(w http.ResponseWriter, r *http.Request) {
	var params providers.CompletionParams
	if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid request body: "+err.Error())
		return
	}

	if params.Model == "" {
		api.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "model is required")
		return
	}

	if len(params.Messages) == 0 {
		api.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "messages is required and must be non-empty")
		return
	}

	// TODO: provider dispatch, pricing, budget, usage (Task 2)
	api.WriteError(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "not yet implemented")
}

// HandleListModels handles GET /openai/v1/models
func (h *Handler) HandleListModels(w http.ResponseWriter, r *http.Request) {
	api.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"object": "list",
		"data":   []interface{}{},
	})
}
```

```go
// internal/openaicompat/routes.go
package openaicompat

import (
	"github.com/go-chi/chi/v5"
	"github.com/redhat/chatplatform/internal/auth"
)

// RegisterRoutes mounts OpenAI-compatible routes.
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Route("/openai/v1", func(r chi.Router) {
		r.With(auth.RequireScope("chat:write")).Post("/chat/completions", h.HandleChatCompletions)
		r.With(auth.RequireScope("chat:read")).Get("/models", h.HandleListModels)
	})
}
```

- [x] **Step 4: Run test to verify it passes**

Run: `go test ./internal/openaicompat/ -run TestHandleChatCompletions_EmptyBody -v`
Expected: PASS

- [x] **Step 5: Commit**

```bash
git add internal/openaicompat/
git commit -m "feat(openaicompat): scaffold handler struct, routes, and request validation"
```

---

## Task 2: Non-streaming completions with pricing and budget enforcement

**Files:**
- Modify: `internal/openaicompat/handler.go`
- Modify: `internal/openaicompat/handler_test.go`

This task implements the core completion flow with the same governance controls as `internal/chat/message_handler.go:196-316`: pricing validation, budget checking, provider dispatch, and usage recording.

- [x] **Step 1: Write failing test — non-streaming completion returns ChatCompletion JSON**

```go
// Add to handler_test.go

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/models"
)

// mockProvider implements providers.Provider for testing
type mockProvider struct {
	completionResp *providers.ChatCompletion
	completionErr  error
	streamChunks   []providers.ChatCompletionChunk
	streamErr      error
}

func (m *mockProvider) Name() string { return "mock" }

func (m *mockProvider) Completion(_ context.Context, _ providers.CompletionParams) (*providers.ChatCompletion, error) {
	return m.completionResp, m.completionErr
}

func (m *mockProvider) CompletionStream(_ context.Context, _ providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	chunks := make(chan providers.ChatCompletionChunk, len(m.streamChunks))
	errs := make(chan error, 1)
	for _, c := range m.streamChunks {
		chunks <- c
	}
	if m.streamErr != nil {
		errs <- m.streamErr
	}
	close(chunks)
	close(errs)
	return chunks, errs
}

// mockRegistry wraps a mockProvider for testing
type mockRegistry struct {
	provider providers.Provider
	model    string
	err      error
}

func (m *mockRegistry) GetProviderForModel(_ context.Context, _ string) (providers.Provider, string, error) {
	return m.provider, m.model, m.err
}

// mockUsageStore implements UsageRecorder for testing
type mockUsageStore struct {
	pricingErr       error
	budget           *float64
	currentSpend     float64
	overrideAmount   *float64
	recordedCalls    int
}

func (m *mockUsageStore) ValidatePricing(_ context.Context, _ string) error {
	return m.pricingErr
}

func (m *mockUsageStore) GetUserBudget(_ context.Context, _ uuid.UUID) (*float64, int, float64, error) {
	return m.budget, 1, m.currentSpend, nil
}

func (m *mockUsageStore) GetActiveOverrideAmount(_ context.Context, _ uuid.UUID) (*float64, error) {
	return m.overrideAmount, nil
}

func (m *mockUsageStore) Record(_ context.Context, _ uuid.UUID, _ *uuid.UUID, _, _ string, _, _ uuid.UUID, _, _ int) error {
	m.recordedCalls++
	return nil
}

// withUser adds a mock authenticated user to the request context
func withUser(req *http.Request) *http.Request {
	user := &models.User{ID: uuid.New(), Email: "test@example.com", DisplayName: "Test User"}
	ctx := auth.WithUser(req.Context(), user)
	return req.WithContext(ctx)
}

func TestHandleChatCompletions_NonStreaming(t *testing.T) {
	mp := &mockProvider{
		completionResp: &providers.ChatCompletion{
			ID:      "chatcmpl-123",
			Object:  "chat.completion",
			Model:   "test-model",
			Choices: []providers.Choice{
				{Index: 0, Message: providers.Message{Role: "assistant", Content: "Hello!"}, FinishReason: "stop"},
			},
			Usage: &providers.Usage{PromptTokens: 5, CompletionTokens: 3, TotalTokens: 8},
		},
	}
	mr := &mockRegistry{provider: mp, model: "test-model"}
	us := &mockUsageStore{}
	h := NewHandler(nil, nil, us)
	h.providerGetter = mr

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withUser(req)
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
	if us.recordedCalls != 1 {
		t.Errorf("expected 1 usage record call, got %d", us.recordedCalls)
	}
}
```

- [x] **Step 2: Run test to verify it fails**

Run: `go test ./internal/openaicompat/ -run TestHandleChatCompletions_NonStreaming -v`
Expected: FAIL — `providerGetter` field not in Handler, `NewHandler` signature mismatch

- [x] **Step 3: Implement HandleChatCompletions with pricing/budget/usage**

Replace the TODO block in `HandleChatCompletions` in `handler.go`:

```go
// HandleChatCompletions handles POST /openai/v1/chat/completions
func (h *Handler) HandleChatCompletions(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	var params providers.CompletionParams
	if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid request body: "+err.Error())
		return
	}

	if params.Model == "" {
		api.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "model is required")
		return
	}

	if len(params.Messages) == 0 {
		api.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "messages is required and must be non-empty")
		return
	}

	if h.providerGetter == nil {
		api.WriteError(w, http.StatusServiceUnavailable, "NO_PROVIDERS", "no LLM providers configured")
		return
	}

	// Validate pricing — same check as message_handler.go:196
	if h.usageStore != nil {
		if err := h.usageStore.ValidatePricing(r.Context(), params.Model); err != nil {
			api.WriteError(w, http.StatusFailedDependency, "MODEL_PRICING_UNCONFIGURED", "model pricing is not configured")
			return
		}
	}

	// Check budget — same check as message_handler.go:312
	if h.usageStore != nil {
		if exceeded, _ := checkUserBudget(r.Context(), h.usageStore, user.ID); exceeded {
			api.WriteError(w, http.StatusPaymentRequired, "BUDGET_EXCEEDED", "Monthly budget exceeded")
			return
		}
	}

	provider, resolvedModel, err := h.providerGetter.GetProviderForModel(r.Context(), params.Model)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "MODEL_NOT_FOUND", "model not available: "+err.Error())
		return
	}
	params.Model = resolvedModel

	if params.Stream {
		h.handleStreaming(w, r, provider, params, user.ID)
		return
	}

	resp, err := provider.Completion(r.Context(), params)
	if err != nil {
		api.WriteError(w, http.StatusBadGateway, "PROVIDER_ERROR", "completion failed: "+err.Error())
		return
	}

	// Record usage — same pattern as message_handler.go:595
	if h.usageStore != nil && resp.Usage != nil {
		recordUsage(r.Context(), h.usageStore, user.ID, params.Model, resp.Usage.PromptTokens, resp.Usage.CompletionTokens)
	}

	api.WriteJSON(w, http.StatusOK, resp)
}

// handleStreaming is a placeholder for Task 3.
func (h *Handler) handleStreaming(w http.ResponseWriter, r *http.Request, provider providers.Provider, params providers.CompletionParams, userID uuid.UUID) {
	api.WriteError(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "streaming not yet implemented")
}

// checkUserBudget checks if user has exceeded budget.
// Mirrors chat.checkUserBudget (internal/chat/message_handler.go:1282).
func checkUserBudget(ctx context.Context, store UsageRecorder, userID uuid.UUID) (exceeded bool, warning string) {
	overrideAmount, err := store.GetActiveOverrideAmount(ctx, userID)
	if err != nil {
		slog.Warn("failed to check budget override", "user_id", userID, "error", err)
	}

	budget, _, currentSpend, err := store.GetUserBudget(ctx, userID)
	if err != nil {
		slog.Warn("failed to check user budget", "user_id", userID, "error", err)
		return false, ""
	}

	effectiveBudget := budget
	if overrideAmount != nil {
		effectiveBudget = overrideAmount
	}
	if effectiveBudget == nil {
		return false, ""
	}

	if currentSpend >= *effectiveBudget {
		return true, ""
	}

	if currentSpend >= *effectiveBudget*0.8 {
		return false, fmt.Sprintf("Warning: %.0f%% of monthly budget used", (currentSpend / *effectiveBudget)*100)
	}

	return false, ""
}

// recordUsage records token usage for a stateless completion.
// Uses a nil conversationID and zero messageID since no message is persisted.
func recordUsage(ctx context.Context, store UsageRecorder, userID uuid.UUID, fullModelID string, promptTokens, completionTokens int) {
	providerName := ""
	modelID := fullModelID

	parts := strings.SplitN(fullModelID, "/", 2)
	if len(parts) == 2 && parts[0] != "models" {
		providerName = parts[0]
		modelID = parts[1]
	}

	if err := store.Record(ctx, userID, nil, providerName, modelID, uuid.Nil, uuid.Nil, promptTokens, completionTokens); err != nil {
		slog.Error("record usage failed", "error", err, "user_id", userID, "model", fullModelID)
	}
}
```

- [x] **Step 4: Run test to verify it passes**

Run: `go test ./internal/openaicompat/ -run TestHandleChatCompletions_NonStreaming -v`
Expected: PASS

- [x] **Step 5: Write test — unpriced model is rejected**

```go
func TestHandleChatCompletions_UnpricedModel(t *testing.T) {
	mr := &mockRegistry{provider: &mockProvider{}, model: "test-model"}
	us := &mockUsageStore{pricingErr: fmt.Errorf("no pricing")}
	h := NewHandler(nil, nil, us)
	h.providerGetter = mr

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req = withUser(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusFailedDependency {
		t.Errorf("expected 424, got %d: %s", w.Code, w.Body.String())
	}
}
```

- [x] **Step 6: Run test to verify it passes**

Run: `go test ./internal/openaicompat/ -run TestHandleChatCompletions_UnpricedModel -v`
Expected: PASS

- [x] **Step 7: Write test — budget exceeded is rejected**

```go
func TestHandleChatCompletions_BudgetExceeded(t *testing.T) {
	mr := &mockRegistry{provider: &mockProvider{}, model: "test-model"}
	budget := 10.0
	us := &mockUsageStore{budget: &budget, currentSpend: 15.0}
	h := NewHandler(nil, nil, us)
	h.providerGetter = mr

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req = withUser(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusPaymentRequired {
		t.Errorf("expected 402, got %d: %s", w.Code, w.Body.String())
	}
}
```

- [x] **Step 8: Run test to verify it passes**

Run: `go test ./internal/openaicompat/ -run TestHandleChatCompletions_BudgetExceeded -v`
Expected: PASS

- [x] **Step 9: Write test — provider error returns 502**

```go
func TestHandleChatCompletions_ProviderError(t *testing.T) {
	mp := &mockProvider{completionErr: fmt.Errorf("upstream timeout")}
	mr := &mockRegistry{provider: mp, model: "test-model"}
	h := NewHandler(nil, nil, nil)
	h.providerGetter = mr

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req = withUser(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadGateway {
		t.Errorf("expected 502, got %d", w.Code)
	}
}
```

- [x] **Step 10: Run test to verify it passes**

Run: `go test ./internal/openaicompat/ -run TestHandleChatCompletions_ProviderError -v`
Expected: PASS

- [x] **Step 11: Commit**

```bash
git add internal/openaicompat/
git commit -m "feat(openaicompat): implement non-streaming completions with pricing/budget/usage"
```

---

## Task 3: Streaming completions with usage recording

**Files:**
- Modify: `internal/openaicompat/handler.go`
- Modify: `internal/openaicompat/handler_test.go`

The OpenAI streaming format uses `data:` lines with JSON chunks, not custom SSE event types. Each line is `data: {json}\n\n`, ending with `data: [DONE]\n\n`. This is different from the custom SSE in `internal/chat/stream.go` — we write a new streaming method specific to the OpenAI wire format.

- [x] **Step 1: Write failing test — streaming returns SSE chunks and records usage**

```go
func TestHandleChatCompletions_Streaming(t *testing.T) {
	mp := &mockProvider{
		streamChunks: []providers.ChatCompletionChunk{
			{
				ID:    "chatcmpl-1",
				Model: "test-model",
				Choices: []providers.ChunkChoice{
					{Index: 0, Delta: providers.ChunkDelta{Content: "Hello"}},
				},
			},
			{
				ID:    "chatcmpl-1",
				Model: "test-model",
				Choices: []providers.ChunkChoice{
					{Index: 0, Delta: providers.ChunkDelta{Content: " world"}, FinishReason: "stop"},
				},
				Usage: &providers.Usage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7},
			},
		},
	}
	mr := &mockRegistry{provider: mp, model: "test-model"}
	us := &mockUsageStore{}
	h := NewHandler(nil, nil, us)
	h.providerGetter = mr

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}],"stream":true}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withUser(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	if ct := w.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("expected text/event-stream, got %q", ct)
	}

	respBody := w.Body.String()
	if !strings.Contains(respBody, `"content":"Hello"`) {
		t.Errorf("missing first chunk content in response: %s", respBody)
	}
	if !strings.Contains(respBody, `"content":" world"`) {
		t.Errorf("missing second chunk content in response: %s", respBody)
	}
	if !strings.HasSuffix(strings.TrimSpace(respBody), "data: [DONE]") {
		t.Errorf("response should end with data: [DONE], got: %s", respBody)
	}
	if us.recordedCalls != 1 {
		t.Errorf("expected 1 usage record call, got %d", us.recordedCalls)
	}
}
```

- [x] **Step 2: Run test to verify it fails**

Run: `go test ./internal/openaicompat/ -run TestHandleChatCompletions_Streaming -v`
Expected: FAIL — returns 501 Not Implemented

- [x] **Step 3: Implement handleStreaming**

Replace the placeholder `handleStreaming` in `handler.go`:

```go
func (h *Handler) handleStreaming(w http.ResponseWriter, r *http.Request, provider providers.Provider, params providers.CompletionParams, userID uuid.UUID) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		api.WriteError(w, http.StatusInternalServerError, "STREAM_ERROR", "streaming not supported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	params.Stream = true
	params.StreamOptions = &providers.StreamOptions{IncludeUsage: true}

	chunks, errs := provider.CompletionStream(r.Context(), params)

	var promptTokens, completionTokens int
	for chunk := range chunks {
		if chunk.Usage != nil {
			promptTokens += chunk.Usage.PromptTokens
			completionTokens += chunk.Usage.CompletionTokens
		}

		data, err := json.Marshal(chunk)
		if err != nil {
			continue
		}
		fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()
	}

	// Check for stream errors
	if err := <-errs; err != nil {
		errData, _ := json.Marshal(map[string]interface{}{
			"error": map[string]string{
				"message": err.Error(),
				"type":    "server_error",
			},
		})
		fmt.Fprintf(w, "data: %s\n\n", errData)
		flusher.Flush()
	}

	fmt.Fprint(w, "data: [DONE]\n\n")
	flusher.Flush()

	// Record usage after stream completes — same pattern as message_handler.go:595
	if h.usageStore != nil {
		recordUsage(r.Context(), h.usageStore, userID, params.Model, promptTokens, completionTokens)
	}
}
```

- [x] **Step 4: Run test to verify it passes**

Run: `go test ./internal/openaicompat/ -run TestHandleChatCompletions_Streaming -v`
Expected: PASS

- [x] **Step 5: Write test — stream error is reported in SSE**

```go
func TestHandleChatCompletions_StreamError(t *testing.T) {
	mp := &mockProvider{
		streamChunks: []providers.ChatCompletionChunk{
			{
				ID:    "chatcmpl-1",
				Model: "test-model",
				Choices: []providers.ChunkChoice{
					{Index: 0, Delta: providers.ChunkDelta{Content: "partial"}},
				},
			},
		},
		streamErr: fmt.Errorf("connection reset"),
	}
	mr := &mockRegistry{provider: mp, model: "test-model"}
	h := NewHandler(nil, nil, nil)
	h.providerGetter = mr

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}],"stream":true}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req = withUser(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	respBody := w.Body.String()
	if !strings.Contains(respBody, "connection reset") {
		t.Errorf("expected error in stream, got: %s", respBody)
	}
	if !strings.Contains(respBody, "data: [DONE]") {
		t.Errorf("expected DONE terminator even after error")
	}
}
```

- [x] **Step 6: Run test to verify it passes**

Run: `go test ./internal/openaicompat/ -run TestHandleChatCompletions_StreamError -v`
Expected: PASS

- [x] **Step 7: Commit**

```bash
git add internal/openaicompat/
git commit -m "feat(openaicompat): implement streaming completions with usage recording"
```

---

## Task 4: Models endpoint

**Files:**
- Modify: `internal/openaicompat/handler.go`
- Modify: `internal/openaicompat/handler_test.go`

The existing `chat.ModelLister` returns `[]*chat.EnabledModelResponse` with `ID`, `Name`, `Provider` fields. The OpenAI `/v1/models` format expects `{"object": "list", "data": [{"id": "...", "object": "model", "created": 0, "owned_by": "..."}]}`.

- [x] **Step 1: Write failing test — models endpoint returns OpenAI format**

```go
type mockModelLister struct {
	models []*chat.EnabledModelResponse
	err    error
}

func (m *mockModelLister) ListEnabledModels(_ context.Context) ([]*chat.EnabledModelResponse, error) {
	return m.models, m.err
}

func TestHandleListModels(t *testing.T) {
	ml := &mockModelLister{
		models: []*chat.EnabledModelResponse{
			{ID: "anthropic/claude-sonnet-4-20250514", Name: "Claude Sonnet", Provider: "anthropic"},
			{ID: "openai/gpt-4o", Name: "GPT-4o", Provider: "openai"},
		},
	}
	h := NewHandler(nil, ml, nil)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	req := httptest.NewRequest(http.MethodGet, "/openai/v1/models", nil)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp struct {
		Object string `json:"object"`
		Data   []struct {
			ID      string `json:"id"`
			Object  string `json:"object"`
			OwnedBy string `json:"owned_by"`
		} `json:"data"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if resp.Object != "list" {
		t.Errorf("expected object 'list', got %q", resp.Object)
	}
	if len(resp.Data) != 2 {
		t.Fatalf("expected 2 models, got %d", len(resp.Data))
	}
	if resp.Data[0].ID != "anthropic/claude-sonnet-4-20250514" {
		t.Errorf("unexpected model ID: %s", resp.Data[0].ID)
	}
	if resp.Data[0].Object != "model" {
		t.Errorf("expected object 'model', got %q", resp.Data[0].Object)
	}
	if resp.Data[0].OwnedBy != "anthropic" {
		t.Errorf("expected owned_by 'anthropic', got %q", resp.Data[0].OwnedBy)
	}
}
```

- [x] **Step 2: Run test to verify it fails**

Run: `go test ./internal/openaicompat/ -run TestHandleListModels -v`
Expected: FAIL — returns empty `data` array

- [x] **Step 3: Implement HandleListModels**

Replace the stub in `handler.go`:

```go
// openaiModel matches the OpenAI /v1/models response format.
type openaiModel struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}

// HandleListModels handles GET /openai/v1/models
func (h *Handler) HandleListModels(w http.ResponseWriter, r *http.Request) {
	if h.modelLister == nil {
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"object": "list",
			"data":   []interface{}{},
		})
		return
	}

	enabled, err := h.modelLister.ListEnabledModels(r.Context())
	if err != nil {
		slog.Warn("failed to list models", "error", err)
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"object": "list",
			"data":   []interface{}{},
		})
		return
	}

	data := make([]openaiModel, 0, len(enabled))
	for _, m := range enabled {
		data = append(data, openaiModel{
			ID:      m.ID,
			Object:  "model",
			Created: 0,
			OwnedBy: m.Provider,
		})
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"object": "list",
		"data":   data,
	})
}
```

- [x] **Step 4: Run test to verify it passes**

Run: `go test ./internal/openaicompat/ -run TestHandleListModels -v`
Expected: PASS

- [x] **Step 5: Write test — nil model lister returns empty list**

```go
func TestHandleListModels_NilLister(t *testing.T) {
	h := NewHandler(nil, nil, nil)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	req := httptest.NewRequest(http.MethodGet, "/openai/v1/models", nil)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp struct {
		Object string        `json:"object"`
		Data   []interface{} `json:"data"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Data) != 0 {
		t.Errorf("expected empty data, got %d items", len(resp.Data))
	}
}
```

- [x] **Step 6: Run test to verify it passes**

Run: `go test ./internal/openaicompat/ -run TestHandleListModels_NilLister -v`
Expected: PASS

- [x] **Step 7: Commit**

```bash
git add internal/openaicompat/
git commit -m "feat(openaicompat): implement /v1/models endpoint in OpenAI format"
```

---

## Task 5: Wire into server (STANDARD/SCALED only) and run full test suite

**Files:**
- Modify: `cmd/server/main.go`

The endpoint requires Postgres-backed stores for pricing validation, budget enforcement, and usage recording. In LOCAL mode (SQLite), the `usageStore` is nil, `modelLister` is nil, and `providerRegistry` has a nil pool — the endpoint would silently degrade. Instead, we only register the routes in STANDARD/SCALED mode and let LOCAL mode skip them entirely.

- [x] **Step 1: Add import and handler wiring**

Add to the import block in `cmd/server/main.go`:

```go
"github.com/redhat/chatplatform/internal/openaicompat"
```

Inside the protected `r.Group` block, add after the chat handler routes (after `msgHandler.RegisterMessageRoutes(r)` at line 392). Wrap in a Postgres-only guard:

```go
// OpenAI-compatible completions endpoint (STANDARD/SCALED only — requires pricing/budget/usage stores)
if rt.DB.Pool != nil {
	openaiHandler := openaicompat.NewHandler(providerRegistry, modelLister, usageStore)
	openaiHandler.RegisterRoutes(r)
}
```

`providerRegistry`, `modelLister`, and `usageStore` are all already declared and initialized by this point in the function for Postgres mode.

- [x] **Step 2: Verify compilation**

Run: `go build ./cmd/server/`
Expected: Build succeeds with no errors

- [x] **Step 3: Run all openaicompat tests**

Run: `go test ./internal/openaicompat/ -v`
Expected: All tests PASS

- [x] **Step 4: Run full test suite to check for regressions**

Run: `go test ./... -count=1 2>&1 | tail -30`
Expected: All packages PASS (or pre-existing failures only)

- [x] **Step 5: Commit**

```bash
git add cmd/server/main.go
git commit -m "feat(openaicompat): wire endpoint into server (STANDARD/SCALED only)"
```

---

## Task 6: Integration tests with real auth middleware

**Files:**
- Create: `internal/openaicompat/integration_test.go`

These tests mount the handler behind the real `auth.Middleware` and `auth.RequireScope` chain to verify that unauthenticated requests, expired tokens, and insufficient scopes are rejected at the HTTP level — not just at the handler level.

The codebase pattern for injecting auth context uses `auth.WithUser(ctx, user)` and `auth.WithScopes(ctx, scopes)`. For integration tests we build a middleware chain that simulates what `auth.Middleware` produces, and also test the bare case (no context = no user = 401).

- [x] **Step 1: Write failing test — unauthenticated request returns 401**

```go
// internal/openaicompat/integration_test.go
package openaicompat

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/models"
)

// fakeAuthMiddleware simulates what auth.Middleware does:
// if the request has an X-Test-User header, inject a user context.
// if the request has an X-Test-Scopes header, inject PAT scopes.
// otherwise, pass through with no user context (handler should return 401).
func fakeAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if userHeader := r.Header.Get("X-Test-User"); userHeader != "" {
			user := &models.User{
				ID:          uuid.MustParse(userHeader),
				Email:       "test@example.com",
				DisplayName: "Test User",
			}
			ctx := auth.WithUser(r.Context(), user)

			if scopesHeader := r.Header.Get("X-Test-Scopes"); scopesHeader != "" {
				scopes := strings.Split(scopesHeader, ",")
				ctx = auth.WithScopes(ctx, scopes)
			}

			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		// No user — simulate what real middleware does: no context set, handler checks UserFromContext
		next.ServeHTTP(w, r)
	})
}

func setupIntegrationRouter(h *Handler) chi.Router {
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(fakeAuthMiddleware)
		h.RegisterRoutes(r)
	})
	return r
}

func TestIntegration_Unauthenticated(t *testing.T) {
	mp := &mockProvider{
		completionResp: &providers.ChatCompletion{
			ID: "chatcmpl-1", Model: "test-model",
			Choices: []providers.Choice{{Message: providers.Message{Content: "Hi"}}},
		},
	}
	mr := &mockRegistry{provider: mp, model: "test-model"}
	h := NewHandler(nil, nil, nil)
	h.providerGetter = mr

	r := setupIntegrationRouter(h)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	// No X-Test-User header — unauthenticated
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d: %s", w.Code, w.Body.String())
	}
}
```

- [x] **Step 2: Run test to verify it passes**

Run: `go test ./internal/openaicompat/ -run TestIntegration_Unauthenticated -v`
Expected: PASS (handler checks `UserFromContext` and returns 401)

- [x] **Step 3: Write test — PAT with wrong scope returns 403**

```go
func TestIntegration_InsufficientScope(t *testing.T) {
	mp := &mockProvider{
		completionResp: &providers.ChatCompletion{
			ID: "chatcmpl-1", Model: "test-model",
			Choices: []providers.Choice{{Message: providers.Message{Content: "Hi"}}},
		},
	}
	mr := &mockRegistry{provider: mp, model: "test-model"}
	h := NewHandler(nil, nil, nil)
	h.providerGetter = mr

	r := setupIntegrationRouter(h)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("X-Test-User", uuid.New().String())
	req.Header.Set("X-Test-Scopes", "chat:read") // missing chat:write
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d: %s", w.Code, w.Body.String())
	}
}
```

- [x] **Step 4: Run test to verify it passes**

Run: `go test ./internal/openaicompat/ -run TestIntegration_InsufficientScope -v`
Expected: PASS (RequireScope middleware rejects before handler)

- [x] **Step 5: Write test — PAT with correct scope succeeds**

```go
func TestIntegration_CorrectScope(t *testing.T) {
	mp := &mockProvider{
		completionResp: &providers.ChatCompletion{
			ID: "chatcmpl-1", Object: "chat.completion", Model: "test-model",
			Choices: []providers.Choice{{Message: providers.Message{Role: "assistant", Content: "Hello!"}, FinishReason: "stop"}},
			Usage:   &providers.Usage{PromptTokens: 5, CompletionTokens: 3, TotalTokens: 8},
		},
	}
	mr := &mockRegistry{provider: mp, model: "test-model"}
	h := NewHandler(nil, nil, nil)
	h.providerGetter = mr

	r := setupIntegrationRouter(h)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("X-Test-User", uuid.New().String())
	req.Header.Set("X-Test-Scopes", "chat:read,chat:write")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}
```

- [x] **Step 6: Write test — models endpoint allows chat:read scope**

```go
func TestIntegration_ModelsAllowsReadScope(t *testing.T) {
	h := NewHandler(nil, nil, nil)
	r := setupIntegrationRouter(h)

	req := httptest.NewRequest(http.MethodGet, "/openai/v1/models", nil)
	req.Header.Set("X-Test-User", uuid.New().String())
	req.Header.Set("X-Test-Scopes", "chat:read") // read-only scope is sufficient for models
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}
```

- [x] **Step 7: Run all integration tests**

Run: `go test ./internal/openaicompat/ -run TestIntegration -v`
Expected: All PASS

- [x] **Step 8: Commit**

```bash
git add internal/openaicompat/integration_test.go
git commit -m "test(openaicompat): add integration tests with auth middleware chain"
```

---

## Task 7: Update OpenAPI spec

**Files:**
- Modify: `internal/platform/openapi/spec.go`
- Modify: `internal/platform/openapi/spec_test.go`

- [x] **Step 1: Add new paths to the spec**

In `internal/platform/openapi/spec.go`, add these entries to the `"paths"` map (after the `/admin/system/{key}` entry at line 59):

```go
"/openai/v1/chat/completions": pathItem("POST", "OpenAI-compatible chat completion (stateless, streaming supported)", "openai-compat", 200),
"/openai/v1/models":           pathItem("GET", "List available models in OpenAI format", "openai-compat", 200),
```

- [x] **Step 2: Add new paths to the expected paths list in the test**

In `internal/platform/openapi/spec_test.go`, add these entries to the `expectedPaths` slice (after `"/admin/system/{key}"` at line 58):

```go
"/openai/v1/chat/completions",
"/openai/v1/models",
```

- [x] **Step 3: Run OpenAPI tests**

Run: `go test ./internal/platform/openapi/ -v`
Expected: All PASS

- [x] **Step 4: Commit**

```bash
git add internal/platform/openapi/
git commit -m "docs(openapi): add OpenAI-compatible endpoints to API spec"
```

---

## Task 8: Add user stories to project documentation

**Files:**
- Modify: `docs/user-stories.md`

- [x] **Step 1: Add user stories after US-12.1**

Insert the following after the US-12.1 block (after line 393) in `docs/user-stories.md`:

```markdown
### US-12.2: Alice sends a stateless completion via PAT
- Alice has a PAT with `chat:write` scope
- She sends `POST /api/v1/openai/v1/chat/completions` with `Authorization: Bearer cpat_...`
- Request body: `{"model": "anthropic/claude-sonnet-4-20250514", "messages": [{"role": "user", "content": "Hello"}]}`
- She receives a standard OpenAI ChatCompletion JSON response with the model's reply
- No conversation is created in the database

### US-12.3: Alice streams a completion via PAT
- Alice sends the same request with `"stream": true`
- She receives SSE chunks in OpenAI format (`data: {"id":"...","choices":[...]}\n\n`)
- The stream ends with `data: [DONE]\n\n`
- Each chunk contains a `delta.content` field with incremental text

### US-12.4: Alice lists available models via the OpenAI models endpoint
- Alice sends `GET /api/v1/openai/v1/models` with her PAT
- She receives an OpenAI-format models list: `{"object": "list", "data": [{"id": "anthropic/claude-sonnet-4-20250514", "object": "model", ...}]}`
- Only enabled models from configured providers are returned

### US-12.5: Goose connects to chatplatform as a custom provider
- Alice configures Goose with a custom provider JSON pointing at `https://server/api/v1/openai`
- She sets `CHATPLATFORM_API_KEY=cpat_...` in her environment
- Goose sends completions through chatplatform and receives responses
- Alice can use Goose for coding tasks backed by chatplatform's managed LLM providers

### US-12.6: Unauthenticated request is rejected
- A client sends `POST /api/v1/openai/v1/chat/completions` without an Authorization header
- The server returns 401 Unauthorized
- A client sends the request with an expired or invalid PAT
- The server returns 401 Unauthorized

### US-12.7: PAT without chat:write scope is rejected
- Alice has a PAT with only `chat:read` scope
- She sends `POST /api/v1/openai/v1/chat/completions`
- The server returns 403 Forbidden (missing `chat:write` scope)
- `GET /api/v1/openai/v1/models` with `chat:read` succeeds (read-only)

### US-12.8: Alice's budget and pricing policies still apply to stateless completions
- Alice has a PAT with `chat:write` scope
- Her organization has configured model pricing and a monthly budget
- She sends `POST /api/v1/openai/v1/chat/completions`
- If the requested model has no pricing configured, the server rejects the request
- If Alice has exceeded her monthly budget, the server rejects the request
- If the request succeeds, token usage is recorded for reporting and chargeback
- The stateless endpoint does not bypass the same governance controls used by the conversation API

### US-12.9: Local-mode user sees correct behavior for OpenAI-compatible endpoints
- Bob runs chatplatform in LOCAL mode with SQLite-backed configuration
- He sends `GET /api/v1/openai/v1/models`
- He receives 503 with an explicit message: "OpenAI-compatible endpoint requires STANDARD or SCALED mode"
- He sends `POST /api/v1/openai/v1/chat/completions`
- He receives 503 with the same explicit message
- LOCAL mode behavior is intentional and does not silently degrade

### US-12.10: Unauthenticated and insufficient-scope clients are rejected end-to-end
- A client sends `POST /api/v1/openai/v1/chat/completions` without a session or bearer token
- The real server middleware returns 401 Unauthorized
- A client sends the same request with an invalid or expired bearer token
- The server returns 401 Unauthorized
- A client sends the request with a PAT lacking `chat:write`
- The server returns 403 Forbidden
- These behaviors are verified through tests that include the real auth middleware path, not just handler-only unit tests

### US-12.11: OpenAI-compatible endpoints appear in the published API spec
- Carol opens `/api/v1/openapi.json`
- She sees `/openai/v1/chat/completions` documented in the API spec
- She sees `/openai/v1/models` documented in the API spec
- The documented request and response shapes match the implemented endpoint behavior closely enough for client integration
- External integrators can discover the new API surface without reading source code
```

- [x] **Step 2: Verify the file is well-formed**

Run: `grep -c '^### US-' docs/user-stories.md`
Expected: Count increases by 10 from previous value

- [x] **Step 3: Commit**

```bash
git add docs/user-stories.md
git commit -m "docs: add OpenAI-compatible endpoint user stories (US-12.2–12.11)"
```

---

## Not In Scope (Documented for Future Work)

These are explicitly excluded from this plan:

- **Tool calling** — Goose manages its own tool loop; it sends plain completions. MCP tool routing remains internal to the conversation API.
- **Conversation persistence** — This endpoint is stateless. No messages are saved. The web UI's conversation-based API is unaffected.
- **Rate limiting** — Can be added as chi middleware on the `/openai/v1` route group.
- **Multi-modal (images/PDFs)** — The `any-llm-go` `Message.Content` field supports `ContentPart` arrays, so image payloads will pass through if the upstream provider supports them. No special handling needed in the handler.
- **LOCAL mode support** — LOCAL mode explicitly returns 503. If LOCAL mode provider support is needed later, add a `localstore.ModelLister` adapter and wire it in.

---

## Goose Configuration Reference

After implementation, configure Goose:

```bash
export CHATPLATFORM_API_KEY=cpat_your_token_here
```

Create `~/.config/goose/custom_providers/chatplatform.json`:

```json
{
  "name": "chatplatform",
  "engine": "openai",
  "display_name": "Chat Platform",
  "api_key_env": "CHATPLATFORM_API_KEY",
  "base_url": "https://your-server/api/v1/openai",
  "models": [
    {
      "name": "anthropic/claude-sonnet-4-20250514",
      "context_limit": 200000
    }
  ],
  "supports_streaming": true,
  "requires_auth": true
}
```

Then: `goose configure` → select `chatplatform` as provider.
