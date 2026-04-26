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
	"github.com/redhat/chatplatform/internal/chat"
	"github.com/redhat/chatplatform/pkg/models"
	oaiproto "github.com/redhat/chatplatform/pkg/aigateway/protocol/openai"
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

// mockModelLister implements chat.ModelLister for testing
type mockModelLister struct {
	models []*chat.EnabledModelResponse
	err    error
}

func (m *mockModelLister) ListEnabledModels(_ context.Context) ([]*chat.EnabledModelResponse, error) {
	return m.models, m.err
}

// mockUsageStore implements UsageRecorder for testing
type mockUsageStore struct {
	pricingErr     error
	budget         *float64
	currentSpend   float64
	overrideAmount *float64
	recordedCalls  int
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

func TestHandleChatCompletions_Unauthenticated(t *testing.T) {
	h := NewHandler(nil, nil, nil)

	// Apply a fake auth middleware that enforces auth
	fakeAuth := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Check if user is present
			if auth.UserFromContext(r.Context()) == nil {
				// Return internal format error (simulating auth middleware)
				writeInternalError(w, http.StatusUnauthorized, "UNAUTHORIZED", "no session or token")
				return
			}
			next.ServeHTTP(w, r)
		})
	}

	r := chi.NewRouter()
	r.Use(oaiproto.ErrorRewriterMiddleware) // FIRST - wraps auth errors
	r.Use(fakeAuth)                       // THEN - auth
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	// No withUser() call - request is unauthenticated
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d: %s", w.Code, w.Body.String())
	}

	// Debug: print actual response
	t.Logf("Chat completions response body: %s", w.Body.String())

	// Verify OpenAI error format (should be rewritten by middleware)
	var errResp oaiproto.Error
	if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
		t.Fatalf("failed to decode error response: %v", err)
	}

	if errResp.Error.Type != "authentication_error" {
		t.Errorf("expected type=authentication_error, got %q", errResp.Error.Type)
	}
	if errResp.Error.Message == "" {
		t.Error("expected non-empty error message")
	}
	if errResp.Error.Param != nil {
		t.Errorf("expected param=null, got %v", *errResp.Error.Param)
	}
	if errResp.Error.Code != nil {
		t.Errorf("expected code=null, got %v", *errResp.Error.Code)
	}
}

func TestHandleChatCompletions_NonStreaming(t *testing.T) {
	mp := &mockProvider{
		completionResp: &providers.ChatCompletion{
			ID:     "chatcmpl-123",
			Object: "chat.completion",
			Model:  "test-model",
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

func TestHandleChatCompletions_UnpricedModel(t *testing.T) {
	mp := &mockProvider{}
	mr := &mockRegistry{provider: mp, model: "test-model"}
	us := &mockUsageStore{
		pricingErr: fmt.Errorf("model not priced"),
	}
	h := NewHandler(nil, nil, us)
	h.providerGetter = mr

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"unpriced/model","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withUser(req)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusFailedDependency {
		t.Errorf("expected 424, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleChatCompletions_BudgetExceeded(t *testing.T) {
	mp := &mockProvider{}
	mr := &mockRegistry{provider: mp, model: "test-model"}
	budget := 10.0
	us := &mockUsageStore{
		budget:       &budget,
		currentSpend: 15.0, // Over budget
	}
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

	if w.Code != http.StatusPaymentRequired {
		t.Errorf("expected 402, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleChatCompletions_ProviderError(t *testing.T) {
	mp := &mockProvider{
		completionErr: fmt.Errorf("provider connection failed"),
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

	if w.Code != http.StatusBadGateway {
		t.Errorf("expected 502, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleChatCompletions_Streaming(t *testing.T) {
	mp := &mockProvider{
		streamChunks: []providers.ChatCompletionChunk{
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
	mr := &mockRegistry{provider: mp, model: "test-model"}
	us := &mockUsageStore{}
	h := NewHandler(nil, nil, us)
	h.providerGetter = mr

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"test/model","messages":[{"role":"user","content":"Hi"}],"stream":true,"stream_options":{"include_usage":true}}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withUser(req)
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

	// Verify usage was recorded
	if us.recordedCalls != 1 {
		t.Errorf("expected 1 usage record call, got %d", us.recordedCalls)
	}
}

func TestHandleChatCompletions_StreamError(t *testing.T) {
	mp := &mockProvider{
		streamChunks: []providers.ChatCompletionChunk{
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

func TestHandleListModels(t *testing.T) {
	ml := &mockModelLister{
		models: []*chat.EnabledModelResponse{
			{ID: "gemini/models/gemini-2.5-flash", Name: "Gemini 2.5 Flash", Provider: "gemini"},
			{ID: "ramalama/tinyllama:latest", Name: "TinyLlama", Provider: "ramalama"},
		},
	}
	h := NewHandler(nil, ml, nil)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	req := httptest.NewRequest(http.MethodGet, "/openai/v1/models", nil)
	req = withUser(req)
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

	// Check second model
	model1, ok := data[1].(map[string]interface{})
	if !ok {
		t.Fatalf("expected model to be map, got %T", data[1])
	}
	if model1["id"] != "ramalama/tinyllama:latest" {
		t.Errorf("expected id=ramalama/tinyllama:latest, got %v", model1["id"])
	}
	if model1["owned_by"] != "ramalama" {
		t.Errorf("expected owned_by=ramalama, got %v", model1["owned_by"])
	}
}

func TestHandleListModels_NilLister(t *testing.T) {
	h := NewHandler(nil, nil, nil)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	req := httptest.NewRequest(http.MethodGet, "/openai/v1/models", nil)
	req = withUser(req)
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
	h := NewHandler(nil, nil, nil)

	// Apply a fake auth middleware that enforces auth
	fakeAuth := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Check if user is present
			if auth.UserFromContext(r.Context()) == nil {
				// Return internal format error (simulating auth middleware)
				writeInternalError(w, http.StatusUnauthorized, "UNAUTHORIZED", "no session or token")
				return
			}
			next.ServeHTTP(w, r)
		})
	}

	r := chi.NewRouter()
	r.Use(oaiproto.ErrorRewriterMiddleware) // FIRST - wraps auth errors
	r.Use(fakeAuth)                       // THEN - auth
	h.RegisterRoutes(r)

	req := httptest.NewRequest(http.MethodGet, "/openai/v1/models", nil)
	// No withUser() call - request is unauthenticated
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
	if errResp.Error.Message == "" {
		t.Error("expected non-empty error message")
	}
	if errResp.Error.Param != nil {
		t.Errorf("expected param=null, got %v", *errResp.Error.Param)
	}
	if errResp.Error.Code != nil {
		t.Errorf("expected code=null, got %v", *errResp.Error.Code)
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
