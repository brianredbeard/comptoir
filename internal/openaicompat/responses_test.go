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
	oaiproto "github.com/redhat/chatplatform/pkg/aigateway/protocol/openai"
	"github.com/redhat/chatplatform/pkg/aigateway/runtime"
	"github.com/redhat/chatplatform/pkg/models"
)

// Mock ResponseStore for testing
type mockResponseStore struct {
	responses map[string]*oaiproto.StoredResponse
	getErr    error
	putErr    error
}

func (m *mockResponseStore) Get(id string, principalID string, workspaceID string) (*oaiproto.StoredResponse, error) {
	if m.getErr != nil {
		return nil, m.getErr
	}
	resp, ok := m.responses[id]
	if !ok {
		return nil, oaiproto.ErrResponseNotFound
	}
	// Verify ownership in mock
	if resp.PrincipalID != principalID {
		return nil, oaiproto.ErrResponseUnauthorized
	}
	if resp.WorkspaceID != workspaceID {
		return nil, oaiproto.ErrResponseUnauthorized
	}
	return resp, nil
}

func (m *mockResponseStore) Put(resp *oaiproto.StoredResponse) error {
	if m.putErr != nil {
		return m.putErr
	}
	if m.responses == nil {
		m.responses = make(map[string]*oaiproto.StoredResponse)
	}
	m.responses[resp.ID] = resp
	return nil
}

func TestHandleResponses_BasicNonStreaming(t *testing.T) {
	mockExec := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:      "chatcmpl-test",
			Object:  "chat.completion",
			Created: 1234567890,
			Model:   "gpt-4",
			Choices: []providers.Choice{
				{
					Message: providers.Message{
						Role:    providers.RoleAssistant,
						Content: "The answer is 42",
					},
					FinishReason: providers.FinishReasonStop,
				},
			},
			Usage: &providers.Usage{
				PromptTokens:     10,
				CompletionTokens: 5,
				TotalTokens:      15,
			},
		},
	}

	rt := newTestRuntime(&mockRouter{
		decision: &runtime.RouteDecision{
			Executor:      mockExec,
			ResolvedModel: "gpt-4",
			ProviderName:  "openai",
		},
	}, nil, nil)

	mockStore := &mockResponseStore{}
	handler := NewHandler(rt, WithResponseStore(mockStore))

	reqBody := `{"model":"gpt-4","input":"What is the answer?"}`
	req := httptest.NewRequest("POST", "/openai/v1/responses", strings.NewReader(reqBody))
	req = withUserAndPrincipal(req)

	w := httptest.NewRecorder()
	handler.HandleResponses(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Status: got %d, want 200. Body: %s", w.Code, w.Body.String())
	}

	var resp oaiproto.Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Unmarshal response: %v", err)
	}

	if resp.Object != "response" {
		t.Errorf("Object: got %q, want response", resp.Object)
	}
	if resp.Status != "completed" {
		t.Errorf("Status: got %q, want completed", resp.Status)
	}
	if resp.Model != "gpt-4" {
		t.Errorf("Model: got %q, want gpt-4", resp.Model)
	}
	if len(resp.Output) != 1 {
		t.Fatalf("Output: got %d items, want 1", len(resp.Output))
	}
	if resp.Output[0].Type != "message" {
		t.Errorf("Output type: got %q, want message", resp.Output[0].Type)
	}
	if resp.Usage == nil || resp.Usage.InputTokens != 10 {
		t.Errorf("Usage: got %v, want InputTokens=10", resp.Usage)
	}

	// Verify response was stored
	if len(mockStore.responses) != 1 {
		t.Errorf("Store: got %d responses, want 1", len(mockStore.responses))
	}
}

func TestHandleResponses_WithInstructions(t *testing.T) {
	mockExec := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:      "chatcmpl-test",
			Object:  "chat.completion",
			Created: 1234567890,
			Model:   "gpt-4",
			Choices: []providers.Choice{
				{
					Message: providers.Message{
						Role:    providers.RoleAssistant,
						Content: "42",
					},
				},
			},
		},
	}

	// Track messages sent to executor
	var capturedMessages []providers.Message
	mockExec.completion = &providers.ChatCompletion{
		ID:      "chatcmpl-test",
		Object:  "chat.completion",
		Created: 1234567890,
		Model:   "gpt-4",
		Choices: []providers.Choice{
			{Message: providers.Message{Role: providers.RoleAssistant, Content: "42"}},
		},
	}

	trackingExec := &trackingExecutor{
		executor:         mockExec,
		capturedMessages: &capturedMessages,
	}

	rt := newTestRuntime(&mockRouter{
		decision: &runtime.RouteDecision{
			Executor:      trackingExec,
			ResolvedModel: "gpt-4",
			ProviderName:  "openai",
		},
	}, nil, nil)

	mockStore := &mockResponseStore{}
	handler := NewHandler(rt, WithResponseStore(mockStore))

	reqBody := `{"model":"gpt-4","input":"Answer","instructions":"Be concise"}`
	req := httptest.NewRequest("POST", "/openai/v1/responses", strings.NewReader(reqBody))
	req = withUserAndPrincipal(req)

	w := httptest.NewRecorder()
	handler.HandleResponses(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Status: got %d, want 200. Body: %s", w.Code, w.Body.String())
	}

	// Verify CompletionParams had system message
	if len(capturedMessages) != 2 {
		t.Fatalf("Messages sent to executor: got %d, want 2 (system + user)", len(capturedMessages))
	}
	if capturedMessages[0].Role != providers.RoleSystem {
		t.Errorf("First message role: got %q, want system", capturedMessages[0].Role)
	}
	if capturedMessages[0].Content != "Be concise" {
		t.Errorf("Instructions: got %q, want 'Be concise'", capturedMessages[0].Content)
	}
	if capturedMessages[1].Role != providers.RoleUser {
		t.Errorf("Second message role: got %q, want user", capturedMessages[1].Role)
	}

	// Verify stored response has NO system message in ConversationItems
	if len(mockStore.responses) != 1 {
		t.Fatal("expected 1 stored response")
	}
	var stored *oaiproto.StoredResponse
	for _, v := range mockStore.responses {
		stored = v
		break
	}
	if len(stored.ConversationItems) != 1 {
		t.Errorf("Stored ConversationItems: got %d, want 1 (no system message)", len(stored.ConversationItems))
	}
	if stored.ConversationItems[0].Role != providers.RoleUser {
		t.Errorf("Stored message role: got %q, want user (not system)", stored.ConversationItems[0].Role)
	}
}

func TestHandleResponses_Chaining(t *testing.T) {
	// Use fixed principal ID for ownership matching
	testUserID := uuid.New()

	mockExec := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:      "chatcmpl-chain",
			Object:  "chat.completion",
			Created: 1234567890,
			Model:   "gpt-4",
			Choices: []providers.Choice{
				{Message: providers.Message{Role: providers.RoleAssistant, Content: "Follow-up answer"}},
			},
		},
	}

	var capturedMessages []providers.Message
	trackingExec := &trackingExecutor{
		executor:         mockExec,
		capturedMessages: &capturedMessages,
	}

	rt := newTestRuntime(&mockRouter{
		decision: &runtime.RouteDecision{
			Executor:      trackingExec,
			ResolvedModel: "gpt-4",
			ProviderName:  "openai",
		},
	}, nil, nil)

	// Pre-populate store with previous response owned by test principal
	mockStore := &mockResponseStore{
		responses: map[string]*oaiproto.StoredResponse{
			"resp_previous": {
				ID:          "resp_previous",
				PrincipalID: testUserID.String(),
				WorkspaceID: "", // No workspace
				Model:       "gpt-4",
				CreatedAt:   1234567800,
				ConversationItems: []providers.Message{
					{Role: providers.RoleUser, Content: "First question"},
				},
				Output: []oaiproto.OutputItem{
					{
						Type: "message",
						Role: "assistant",
						Content: []oaiproto.OutputContent{
							{Type: "output_text", Text: "First answer"},
						},
					},
				},
			},
		},
	}

	handler := NewHandler(rt, WithResponseStore(mockStore))

	reqBody := `{"model":"gpt-4","input":"Follow-up question","previous_response_id":"resp_previous"}`
	req := httptest.NewRequest("POST", "/openai/v1/responses", strings.NewReader(reqBody))
	req = withSpecificUserPrincipal(req, testUserID)

	w := httptest.NewRecorder()
	handler.HandleResponses(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Status: got %d, want 200. Body: %s", w.Code, w.Body.String())
	}

	// Verify messages sent to executor include prior conversation
	// Should have: prior user message + prior assistant message + new user message = 3 messages
	if len(capturedMessages) != 3 {
		t.Fatalf("Messages: got %d, want 3 (prior user + prior assistant + new user)", len(capturedMessages))
	}
	if capturedMessages[0].Role != providers.RoleUser {
		t.Errorf("Messages[0]: got %q, want user (from chain)", capturedMessages[0].Role)
	}
	if capturedMessages[0].Content != "First question" {
		t.Errorf("Messages[0] content: got %q, want 'First question'", capturedMessages[0].Content)
	}
	if capturedMessages[1].Role != providers.RoleAssistant {
		t.Errorf("Messages[1]: got %q, want assistant (from chain output)", capturedMessages[1].Role)
	}
	if capturedMessages[1].Content != "First answer" {
		t.Errorf("Messages[1] content: got %q", capturedMessages[1].Content)
	}
	if capturedMessages[2].Role != providers.RoleUser {
		t.Errorf("Messages[2]: got %q, want user (new input)", capturedMessages[2].Role)
	}
	if capturedMessages[2].Content != "Follow-up question" {
		t.Errorf("Messages[2] content: got %q", capturedMessages[2].Content)
	}
}

func TestHandleResponses_PreviousResponseNotFound(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil)
	mockStore := &mockResponseStore{
		responses: map[string]*oaiproto.StoredResponse{},
	}
	handler := NewHandler(rt, WithResponseStore(mockStore))

	reqBody := `{"model":"gpt-4","input":"test","previous_response_id":"nonexistent"}`
	req := httptest.NewRequest("POST", "/openai/v1/responses", strings.NewReader(reqBody))
	req = withUserAndPrincipal(req)

	w := httptest.NewRecorder()
	handler.HandleResponses(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Status: got %d, want 404", w.Code)
	}
}

func TestHandleResponses_ValidationErrors(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil)
	handler := NewHandler(rt)

	tests := []struct {
		name       string
		body       string
		wantStatus int
	}{
		{"empty model", `{"model":"","input":"test"}`, 400},
		{"missing model", `{"input":"test"}`, 400},
		{"nil input", `{"model":"gpt-4"}`, 400},
		{"empty string input", `{"model":"gpt-4","input":""}`, 400},
		{"empty array input", `{"model":"gpt-4","input":[]}`, 400},
		{"unknown input item type", `{"model":"gpt-4","input":[{"type":"unknown"}]}`, 400},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/openai/v1/responses", strings.NewReader(tt.body))
			req = withUserAndPrincipal(req)

			w := httptest.NewRecorder()
			handler.HandleResponses(w, req)

			if w.Code != tt.wantStatus {
				t.Errorf("Status: got %d, want %d. Body: %s", w.Code, tt.wantStatus, w.Body.String())
			}
		})
	}
}

func TestHandleResponses_MaxOutputTokensMapping(t *testing.T) {
	var capturedParams providers.CompletionParams
	mockExec := &captureParamsExecutor{
		capturedParams: &capturedParams,
		completion: &providers.ChatCompletion{
			ID:      "chatcmpl-test",
			Object:  "chat.completion",
			Created: 1234567890,
			Model:   "gpt-4",
			Choices: []providers.Choice{
				{Message: providers.Message{Role: providers.RoleAssistant, Content: "ok"}},
			},
		},
	}

	rt := newTestRuntime(&mockRouter{
		decision: &runtime.RouteDecision{
			Executor:      mockExec,
			ResolvedModel: "gpt-4",
			ProviderName:  "openai",
		},
	}, nil, nil)

	handler := NewHandler(rt)

	reqBody := `{"model":"gpt-4","input":"test","max_output_tokens":150}`
	req := httptest.NewRequest("POST", "/openai/v1/responses", strings.NewReader(reqBody))
	req = withUserAndPrincipal(req)

	w := httptest.NewRecorder()
	handler.HandleResponses(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Status: got %d, want 200. Body: %s", w.Code, w.Body.String())
	}

	// Verify max_output_tokens → MaxTokens
	if capturedParams.MaxTokens == nil || *capturedParams.MaxTokens != 150 {
		t.Errorf("CompletionParams.MaxTokens: got %v, want 150", capturedParams.MaxTokens)
	}
}

func TestHandleResponses_BudgetWarningHeader(t *testing.T) {
	mockExec := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:      "chatcmpl-test",
			Object:  "chat.completion",
			Created: 1234567890,
			Model:   "gpt-4",
			Choices: []providers.Choice{
				{Message: providers.Message{Role: providers.RoleAssistant, Content: "ok"}},
			},
		},
	}

	rt := newTestRuntime(&mockRouter{
		decision: &runtime.RouteDecision{
			Executor:      mockExec,
			ResolvedModel: "gpt-4",
			ProviderName:  "openai",
		},
	}, &mockBudgetChecker{
		budget: core.BudgetResult{Warning: "80% used"},
	}, nil)

	handler := NewHandler(rt)

	reqBody := `{"model":"gpt-4","input":"test"}`
	req := httptest.NewRequest("POST", "/openai/v1/responses", strings.NewReader(reqBody))
	req = withUserAndPrincipal(req)

	w := httptest.NewRecorder()
	handler.HandleResponses(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Status: got %d, want 200", w.Code)
	}

	budgetHeader := w.Header().Get("X-Budget-Warning")
	if budgetHeader != "80% used" {
		t.Errorf("X-Budget-Warning: got %q, want '80%% used'", budgetHeader)
	}
}

// Helper executors for capturing test state

type trackingExecutor struct {
	executor         runtime.Executor
	capturedMessages *[]providers.Message
}

func (t *trackingExecutor) Completion(ctx context.Context, params providers.CompletionParams) (*providers.ChatCompletion, error) {
	*t.capturedMessages = params.Messages
	return t.executor.Completion(ctx, params)
}

func (t *trackingExecutor) CompletionStream(ctx context.Context, params providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	*t.capturedMessages = params.Messages
	return t.executor.CompletionStream(ctx, params)
}

type captureParamsExecutor struct {
	capturedParams *providers.CompletionParams
	completion     *providers.ChatCompletion
}

func (c *captureParamsExecutor) Completion(ctx context.Context, params providers.CompletionParams) (*providers.ChatCompletion, error) {
	*c.capturedParams = params
	return c.completion, nil
}

func (c *captureParamsExecutor) CompletionStream(ctx context.Context, params providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	*c.capturedParams = params
	chunkCh := make(chan providers.ChatCompletionChunk)
	errCh := make(chan error)
	close(chunkCh)
	close(errCh)
	return chunkCh, errCh
}

// withSpecificUserPrincipal creates a request with a specific user ID (for ownership tests)
func withSpecificUserPrincipal(req *http.Request, userID uuid.UUID) *http.Request {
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

func TestHandleResponses_ErrorMessageDoesNotLeak(t *testing.T) {
	// TM-013: Verify that internal errors are logged server-side but
	// return generic messages to the client (no detail leak).
	rt := newTestRuntime(nil, nil, nil)

	mockStore := &mockResponseStore{
		getErr: fmt.Errorf("database connection error: connection refused on host:5432"),
	}
	handler := NewHandler(rt, WithResponseStore(mockStore))

	testUserID := uuid.New()
	reqBody := `{"model":"gpt-4","input":"test","previous_response_id":"resp_123"}`
	req := httptest.NewRequest("POST", "/openai/v1/responses", strings.NewReader(reqBody))
	req = withSpecificUserPrincipal(req, testUserID)

	w := httptest.NewRecorder()
	handler.HandleResponses(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("Status: got %d, want 500", w.Code)
	}

	// Verify response body does NOT contain the internal error detail
	body := w.Body.String()
	if strings.Contains(body, "connection refused") {
		t.Error("Response leaked internal error detail: 'connection refused' should not be in response")
	}
	if strings.Contains(body, "host:5432") {
		t.Error("Response leaked internal error detail: 'host:5432' should not be in response")
	}
	if strings.Contains(body, "database connection error") {
		t.Error("Response leaked internal error detail: 'database connection error' should not be in response")
	}

	// Verify we have a generic, stable message
	var errResp map[string]interface{}
	json.NewDecoder(strings.NewReader(body)).Decode(&errResp)
	if errDetail, ok := errResp["error"].(map[string]interface{}); ok {
		msg := errDetail["message"].(string)
		if msg != "failed to retrieve previous response" {
			t.Errorf("Message: got %q, want 'failed to retrieve previous response'", msg)
		}
	}
}

func TestResponsesRouteRegistration(t *testing.T) {
	mockExec := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:      "chatcmpl-route-test",
			Object:  "chat.completion",
			Created: 1234567890,
			Model:   "gpt-4",
			Choices: []providers.Choice{
				{Message: providers.Message{Role: providers.RoleAssistant, Content: "routed"}},
			},
		},
	}

	rt := newTestRuntime(&mockRouter{
		decision: &runtime.RouteDecision{
			Executor:      mockExec,
			ResolvedModel: "gpt-4",
			ProviderName:  "openai",
		},
	}, nil, nil)

	handler := NewHandler(rt)

	// Register routes through chi router
	r := chi.NewRouter()
	handler.RegisterRoutes(r)

	reqBody := `{"model":"gpt-4","input":"test"}`
	req := httptest.NewRequest("POST", "/openai/v1/responses", strings.NewReader(reqBody))
	req = withUserAndPrincipal(req)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Status: got %d, want 200. Body: %s", w.Code, w.Body.String())
	}

	var resp oaiproto.Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Unmarshal response: %v", err)
	}

	if resp.Object != "response" {
		t.Errorf("Response object: got %q, want response", resp.Object)
	}
}

func TestHandleResponsesStreaming_ToolCallOrder(t *testing.T) {
	// This test verifies tool calls are emitted in provider order, not random map order
	// Run multiple times to catch non-determinism
	for iteration := 0; iteration < 10; iteration++ {
		testUserID := uuid.New()

		// Create streaming executor that emits 3 tool calls in a specific order
		mockStreamExec := &mockStreamingExecutor{
			chunks: []providers.ChatCompletionChunk{
				{
					ID:      "chatcmpl-stream",
					Object:  "chat.completion.chunk",
					Created: 1234567890,
					Model:   "gpt-4",
					Choices: []providers.ChunkChoice{
						{
							Index: 0,
							Delta: providers.ChunkDelta{
								ToolCalls: []providers.ToolCall{
									{ID: "call_aaa", Type: "function", Function: providers.FunctionCall{Name: "first", Arguments: "{}"}},
								},
							},
						},
					},
				},
				{
					ID:      "chatcmpl-stream",
					Object:  "chat.completion.chunk",
					Created: 1234567890,
					Model:   "gpt-4",
					Choices: []providers.ChunkChoice{
						{
							Index: 0,
							Delta: providers.ChunkDelta{
								ToolCalls: []providers.ToolCall{
									{ID: "call_bbb", Type: "function", Function: providers.FunctionCall{Name: "second", Arguments: "{}"}},
								},
							},
						},
					},
				},
				{
					ID:      "chatcmpl-stream",
					Object:  "chat.completion.chunk",
					Created: 1234567890,
					Model:   "gpt-4",
					Choices: []providers.ChunkChoice{
						{
							Index: 0,
							Delta: providers.ChunkDelta{
								ToolCalls: []providers.ToolCall{
									{ID: "call_ccc", Type: "function", Function: providers.FunctionCall{Name: "third", Arguments: "{}"}},
								},
							},
						},
					},
				},
			},
		}

		rt := newTestRuntime(&mockRouter{
			decision: &runtime.RouteDecision{
				Executor:      mockStreamExec,
				ResolvedModel: "gpt-4",
				ProviderName:  "openai",
			},
		}, nil, nil)

		handler := NewHandler(rt)

		reqBody := `{"model":"gpt-4","input":"test","stream":true}`
		req := httptest.NewRequest("POST", "/openai/v1/responses", strings.NewReader(reqBody))
		req = withSpecificUserPrincipal(req, testUserID)

		w := httptest.NewRecorder()
		handler.HandleResponses(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("iteration %d: Status: got %d, want 200. Body: %s", iteration, w.Code, w.Body.String())
		}

		// Parse SSE events
		body := w.Body.String()
		lines := strings.Split(body, "\n")

		// Extract tool call IDs from output_item.added events in order
		var toolCallIDs []string
		for i := 0; i < len(lines); i++ {
			if strings.HasPrefix(lines[i], "event: response.output_item.added") {
				// Next line should be data
				if i+1 < len(lines) && strings.HasPrefix(lines[i+1], "data: ") {
					dataLine := strings.TrimPrefix(lines[i+1], "data: ")
					var event map[string]any
					if err := json.Unmarshal([]byte(dataLine), &event); err == nil {
						if item, ok := event["item"].(map[string]any); ok {
							if itemType, ok := item["type"].(string); ok && itemType == "function_call" {
								if callID, ok := item["call_id"].(string); ok {
									toolCallIDs = append(toolCallIDs, callID)
								}
							}
						}
					}
				}
			}
		}

		// Verify order: call_aaa, call_bbb, call_ccc
		expectedOrder := []string{"call_aaa", "call_bbb", "call_ccc"}
		if len(toolCallIDs) != len(expectedOrder) {
			t.Errorf("iteration %d: got %d tool calls, want %d", iteration, len(toolCallIDs), len(expectedOrder))
			continue
		}
		for i, expected := range expectedOrder {
			if toolCallIDs[i] != expected {
				t.Errorf("iteration %d: tool call[%d]: got %q, want %q (order must be deterministic)", iteration, i, toolCallIDs[i], expected)
			}
		}
	}
}

// mockStreamingExecutor for testing streaming responses
type mockStreamingExecutor struct {
	chunks []providers.ChatCompletionChunk
}

func (m *mockStreamingExecutor) Completion(ctx context.Context, params providers.CompletionParams) (*providers.ChatCompletion, error) {
	return nil, fmt.Errorf("not implemented")
}

func (m *mockStreamingExecutor) CompletionStream(ctx context.Context, params providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	chunkCh := make(chan providers.ChatCompletionChunk, len(m.chunks))
	errCh := make(chan error, 1)

	go func() {
		for _, chunk := range m.chunks {
			chunkCh <- chunk
		}
		close(chunkCh)
		close(errCh)
	}()

	return chunkCh, errCh
}
