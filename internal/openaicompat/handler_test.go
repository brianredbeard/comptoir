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

	r := chi.NewRouter()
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
