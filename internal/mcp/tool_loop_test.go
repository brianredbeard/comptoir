package mcp

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/mcpctrl"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockProvider for testing
type mockProvider struct {
	responses []providers.ChatCompletion
	respIndex int
}

func (m *mockProvider) Name() string {
	return "mock"
}

func (m *mockProvider) Completion(ctx context.Context, params providers.CompletionParams) (*providers.ChatCompletion, error) {
	if m.respIndex >= len(m.responses) {
		return &providers.ChatCompletion{}, nil
	}
	resp := m.responses[m.respIndex]
	m.respIndex++
	return &resp, nil
}

func (m *mockProvider) CompletionStream(ctx context.Context, params providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	chunks := make(chan providers.ChatCompletionChunk, 10)
	errs := make(chan error, 1)

	go func() {
		defer close(chunks)
		defer close(errs)

		if m.respIndex >= len(m.responses) {
			return
		}

		resp := m.responses[m.respIndex]
		m.respIndex++

		// Send content as chunks
		if len(resp.Choices) > 0 {
			content := resp.Choices[0].Message.Content
			if strContent, ok := content.(string); ok {
				// Stream content in chunks
				chunks <- providers.ChatCompletionChunk{
					Model: resp.Model,
					Choices: []providers.ChunkChoice{
						{Delta: providers.ChunkDelta{Content: strContent}},
					},
				}
			}

			// Send tool calls if present
			if len(resp.Choices[0].Message.ToolCalls) > 0 {
				chunks <- providers.ChatCompletionChunk{
					Choices: []providers.ChunkChoice{
						{
							Delta:        providers.ChunkDelta{ToolCalls: resp.Choices[0].Message.ToolCalls},
							FinishReason: providers.FinishReasonToolCalls,
						},
					},
				}
			}

			// Send final chunk with usage
			chunks <- providers.ChatCompletionChunk{
				Model: resp.Model,
				Usage: resp.Usage,
			}
		}

		errs <- nil
	}()

	return chunks, errs
}

// mockSSEWriter for testing
type mockSSEWriter struct {
	tokens      []string
	toolCalls   []map[string]interface{}
	toolResults []map[string]interface{}
}

func (m *mockSSEWriter) WriteToken(content string) error {
	m.tokens = append(m.tokens, content)
	return nil
}

func (m *mockSSEWriter) WriteDone(event interface{}) error {
	return nil
}

func (m *mockSSEWriter) WriteError(code, message string) error {
	return nil
}

func (m *mockSSEWriter) WriteWarning(message string) error {
	return nil
}

func (m *mockSSEWriter) WriteToolCall(data interface{}) error {
	m.toolCalls = append(m.toolCalls, data.(map[string]interface{}))
	return nil
}

func (m *mockSSEWriter) WriteToolResult(data interface{}) error {
	m.toolResults = append(m.toolResults, data.(map[string]interface{}))
	return nil
}

// mockChecker for testing
type mockCheckerTool struct {
	allowed      bool
	lastCheckReq *rebac.CheckRequest
}

func (m *mockCheckerTool) Check(ctx context.Context, req rebac.CheckRequest) (bool, error) {
	m.lastCheckReq = &req
	return m.allowed, nil
}

func (m *mockCheckerTool) LookupResources(ctx context.Context, req rebac.LookupRequest) (*rebac.LookupResult, error) {
	return nil, nil
}

func (m *mockCheckerTool) LookupSubjects(ctx context.Context, req rebac.LookupRequest) ([]string, error) {
	return nil, nil
}

func (m *mockCheckerTool) WriteRelationships(ctx context.Context, updates []rebac.RelationshipUpdate) error {
	return nil
}

func (m *mockCheckerTool) ReadRelationships(ctx context.Context, req rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

func (m *mockCheckerTool) CheckBulk(_ context.Context, _ []rebac.CheckRequest) ([]bool, error) {
	return nil, nil
}

func TestStreamWithToolLoop_NoToolCalls(t *testing.T) {
	ctx := context.Background()

	provider := &mockProvider{
		responses: []providers.ChatCompletion{
			{
				Model: "test-model",
				Choices: []providers.Choice{
					{Message: providers.Message{Content: "Hello, this is a text response"}},
				},
				Usage: &providers.Usage{PromptTokens: 10, CompletionTokens: 20, TotalTokens: 30},
			},
		},
	}

	sse := &mockSSEWriter{}

	params := StreamWithToolLoopParams{
		Provider:       provider,
		Params:         providers.CompletionParams{Model: "test-model", Messages: []providers.Message{}},
		SSE:            sse,
		MaxIterations:  10,
		MaxToolTokens:  4000,
		UserID:         uuid.New(),
		AuditLog:       nil, // No audit for simple test
	}

	content, model, usage, err := StreamWithToolLoop(ctx, params)
	require.NoError(t, err)
	assert.Equal(t, "Hello, this is a text response", content)
	assert.Equal(t, "test-model", model)
	assert.NotNil(t, usage)
	assert.Equal(t, 30, usage.TotalTokens)

	// No tool calls should have been made
	assert.Len(t, sse.toolCalls, 0)
	assert.Len(t, sse.toolResults, 0)
}

func TestStreamWithToolLoop_SingleToolCall(t *testing.T) {
	ctx := context.Background()

	// Response 1: Tool call
	// Response 2: Final text after tool execution
	provider := &mockProvider{
		responses: []providers.ChatCompletion{
			{
				Model: "test-model",
				Choices: []providers.Choice{
					{
						Message: providers.Message{
							ToolCalls: []providers.ToolCall{
								{
									ID: "call_123",
									Function: providers.FunctionCall{
										Name:      "get_weather",
										Arguments: `{"city":"London"}`,
									},
								},
							},
						},
						FinishReason: providers.FinishReasonToolCalls,
					},
				},
			},
			{
				Model: "test-model",
				Choices: []providers.Choice{
					{Message: providers.Message{Content: "The weather in London is 22°C"}},
				},
				Usage: &providers.Usage{PromptTokens: 50, CompletionTokens: 30, TotalTokens: 80},
			},
		},
	}

	mockSession := &mockMCPSessionToolLoop{
		results: map[string]string{
			"get_weather": `22°C, partly cloudy`,
		},
	}

	mockFactory := &mockSessionFactoryToolLoop{
		session: mockSession,
	}

	sse := &mockSSEWriter{}
	checker := &mockCheckerTool{allowed: true}

	serverID := uuid.New()
	routing := map[string]mcpctrl.ToolRouting{
		"get_weather": {
			ServerID:   serverID,
			ToolName:   "get_weather",
			ServerName: "Weather API",
		},
	}

	serverDefs := map[uuid.UUID]interface{}{
		serverID: &MockServerDef{ID: serverID, Name: "Weather API", EndpointURL: "http://test"},
	}

	mockAudit := &mockAuditLogger{}

	params := StreamWithToolLoopParams{
		Provider:         provider,
		Params:           providers.CompletionParams{Model: "test-model", Messages: []providers.Message{}},
		SSE:              sse,
		SessionFactory:   mockFactory,
		ToolRouting:      routing,
		ServerDefs:       serverDefs,
		UserAccessToken:  "test-token",
		MaxIterations:    10,
		MaxToolTokens:    4000,
		Checker:          checker,
		UserID:           uuid.New(),
		AuditLog:         mockAudit,
	}

	content, model, _, err := StreamWithToolLoop(ctx, params)
	require.NoError(t, err)
	assert.Equal(t, "The weather in London is 22°C", content)
	assert.Equal(t, "test-model", model)

	// Should have made 1 tool call
	assert.Len(t, sse.toolCalls, 1)
	assert.Len(t, sse.toolResults, 1)

	// Should have logged 1 audit event
	assert.Len(t, mockAudit.events, 1)
	assert.Equal(t, "mcp.tool_call", mockAudit.events[0].Action)
}

// mockMCPSessionToolLoop for testing
type mockMCPSessionToolLoop struct {
	results map[string]string
}

func (m *mockMCPSessionToolLoop) CallTool(ctx context.Context, name string, args map[string]interface{}) (string, error) {
	return m.results[name], nil
}

func (m *mockMCPSessionToolLoop) Close() error {
	return nil
}

// mockSessionFactoryToolLoop for testing
type mockSessionFactoryToolLoop struct {
	session *mockMCPSessionToolLoop
}

func (m *mockSessionFactoryToolLoop) CreateSession(ctx context.Context, serverDef interface{}, userAccessToken string) (ToolLoopSession, error) {
	return m.session, nil
}

// MockServerDef for testing
type MockServerDef struct {
	ID          uuid.UUID
	Name        string
	EndpointURL string
}

// mockAuditLogger for testing
type mockAuditLogger struct {
	events []*AuditEvent
}

func (m *mockAuditLogger) Log(ctx context.Context, event *AuditEvent) {
	m.events = append(m.events, event)
}

func TestStreamWithToolLoop_FragmentedToolCallName(t *testing.T) {
	// Test that tool call name arriving in fragments is assembled correctly
	ctx := context.Background()

	// Create a streaming provider that sends tool call in fragments
	provider := &fragmentedMockProvider{
		chunks: []providers.ChatCompletionChunk{
			// Chunk 1: ID and partial name
			{
				Model: "test-model",
				Choices: []providers.ChunkChoice{
					{
						Delta: providers.ChunkDelta{
							ToolCalls: []providers.ToolCall{
								{
									ID:   "call_789",
									Type: "function",
									Function: providers.FunctionCall{
										Name: "get_wea", // Partial name
									},
								},
							},
						},
					},
				},
			},
			// Chunk 2: Rest of name (same ID, name continues)
			{
				Choices: []providers.ChunkChoice{
					{
						Delta: providers.ChunkDelta{
							ToolCalls: []providers.ToolCall{
								{
									ID: "call_789",
									Function: providers.FunctionCall{
										Name: "ther", // Name continues
									},
								},
							},
						},
					},
				},
			},
			// Chunk 3: Complete arguments (same ID)
			{
				Choices: []providers.ChunkChoice{
					{
						Delta: providers.ChunkDelta{
							ToolCalls: []providers.ToolCall{
								{
									ID: "call_789",
									Function: providers.FunctionCall{
										Arguments: `{"city":"Paris"}`,
									},
								},
							},
						},
						FinishReason: providers.FinishReasonToolCalls,
					},
				},
			},
			// Chunk 4: Final text response after tool call
			{
				Model: "test-model",
				Choices: []providers.ChunkChoice{
					{Delta: providers.ChunkDelta{Content: "Weather result"}},
				},
			},
			// Chunk 5: Usage
			{
				Model: "test-model",
				Usage: &providers.Usage{PromptTokens: 20, CompletionTokens: 10, TotalTokens: 30},
			},
		},
		finalResponses: []providers.ChatCompletion{
			{
				Model: "test-model",
				Choices: []providers.Choice{
					{Message: providers.Message{Content: "The weather in Paris is 18°C"}},
				},
			},
		},
	}

	mockSession := &mockMCPSessionToolLoop{
		results: map[string]string{
			"get_weather": `18°C, cloudy`,
		},
	}

	serverID := uuid.New()
	routing := map[string]mcpctrl.ToolRouting{
		"get_weather": {
			ServerID:   serverID,
			ToolName:   "get_weather",
			ServerName: "Weather API",
		},
	}

	serverDefs := map[uuid.UUID]interface{}{
		serverID: &MockServerDef{ID: serverID, Name: "Weather API"},
	}

	mockFactory := &mockSessionFactoryToolLoop{session: mockSession}
	sse := &mockSSEWriter{}
	checker := &mockCheckerTool{allowed: true}

	params := StreamWithToolLoopParams{
		Provider:        provider,
		Params:          providers.CompletionParams{Model: "test-model", Messages: []providers.Message{}},
		SSE:             sse,
		SessionFactory:  mockFactory,
		ToolRouting:     routing,
		ServerDefs:      serverDefs,
		MaxIterations:   10,
		MaxToolTokens:   4000,
		Checker:         checker,
		UserID:          uuid.New(),
	}

	content, _, _, err := StreamWithToolLoop(ctx, params)
	require.NoError(t, err)
	assert.Contains(t, content, "18°C")

	// Should have assembled the fragmented tool call into one invocation
	assert.Len(t, sse.toolCalls, 1)
	assert.Equal(t, "get_weather", sse.toolCalls[0]["name"])
	assert.Len(t, sse.toolResults, 1)
}

func TestStreamWithToolLoop_FragmentedArguments(t *testing.T) {
	// Test that tool call arguments arriving in fragments are concatenated correctly
	ctx := context.Background()

	provider := &fragmentedMockProvider{
		chunks: []providers.ChatCompletionChunk{
			// Chunk 1: ID and name
			{
				Choices: []providers.ChunkChoice{
					{
						Delta: providers.ChunkDelta{
							ToolCalls: []providers.ToolCall{
								{
									ID:   "call_abc",
									Type: "function",
									Function: providers.FunctionCall{
										Name: "echo_text",
									},
								},
							},
						},
					},
				},
			},
			// Chunk 2: First part of arguments (same ID)
			{
				Choices: []providers.ChunkChoice{
					{
						Delta: providers.ChunkDelta{
							ToolCalls: []providers.ToolCall{
								{
									ID: "call_abc",
									Function: providers.FunctionCall{
										Arguments: `{"te`,
									},
								},
							},
						},
					},
				},
			},
			// Chunk 3: Middle part of arguments (same ID)
			{
				Choices: []providers.ChunkChoice{
					{
						Delta: providers.ChunkDelta{
							ToolCalls: []providers.ToolCall{
								{
									ID: "call_abc",
									Function: providers.FunctionCall{
										Arguments: `xt":"hel`,
									},
								},
							},
						},
					},
				},
			},
			// Chunk 4: Final part of arguments (same ID)
			{
				Choices: []providers.ChunkChoice{
					{
						Delta: providers.ChunkDelta{
							ToolCalls: []providers.ToolCall{
								{
									ID: "call_abc",
									Function: providers.FunctionCall{
										Arguments: `lo"}`,
									},
								},
							},
						},
						FinishReason: providers.FinishReasonToolCalls,
					},
				},
			},
			// Final response
			{
				Model: "test-model",
				Choices: []providers.ChunkChoice{
					{Delta: providers.ChunkDelta{Content: "Done"}},
				},
			},
		},
		finalResponses: []providers.ChatCompletion{
			{
				Model: "test-model",
				Choices: []providers.Choice{
					{Message: providers.Message{Content: "Echo complete"}},
				},
			},
		},
	}

	mockSession := &mockMCPSessionToolLoop{
		results: map[string]string{
			"echo_text": `hello`,
		},
	}

	serverID := uuid.New()
	routing := map[string]mcpctrl.ToolRouting{
		"echo_text": {
			ServerID: serverID,
			ToolName: "echo_text",
		},
	}

	serverDefs := map[uuid.UUID]interface{}{
		serverID: &MockServerDef{ID: serverID},
	}

	mockFactory := &mockSessionFactoryToolLoop{session: mockSession}
	sse := &mockSSEWriter{}
	checker := &mockCheckerTool{allowed: true}

	params := StreamWithToolLoopParams{
		Provider:        provider,
		Params:          providers.CompletionParams{Model: "test-model", Messages: []providers.Message{}},
		SSE:             sse,
		SessionFactory:  mockFactory,
		ToolRouting:     routing,
		ServerDefs:      serverDefs,
		MaxIterations:   10,
		MaxToolTokens:   4000,
		Checker:         checker,
		UserID:          uuid.New(),
	}

	_, _, _, err := StreamWithToolLoop(ctx, params)
	require.NoError(t, err)

	// Should have assembled fragmented arguments correctly
	assert.Len(t, sse.toolCalls, 1)
	assert.Equal(t, "echo_text", sse.toolCalls[0]["name"])
	// Arguments should be complete JSON after assembly
	assert.Equal(t, `{"text":"hello"}`, sse.toolCalls[0]["arguments"])
}

func TestStreamWithToolLoop_InterleavedToolCalls(t *testing.T) {
	// Test multiple tool calls with interleaved deltas
	ctx := context.Background()

	provider := &fragmentedMockProvider{
		chunks: []providers.ChatCompletionChunk{
			// Chunk 1: Start both tool calls
			{
				Choices: []providers.ChunkChoice{
					{
						Delta: providers.ChunkDelta{
							ToolCalls: []providers.ToolCall{
								{
									ID:   "call_001",
									Type: "function",
									Function: providers.FunctionCall{
										Name: "tool_a",
									},
								},
								{
									ID:   "call_002",
									Type: "function",
									Function: providers.FunctionCall{
										Name: "tool_b",
									},
								},
							},
						},
					},
				},
			},
			// Chunk 2: Arguments for tool_a
			{
				Choices: []providers.ChunkChoice{
					{
						Delta: providers.ChunkDelta{
							ToolCalls: []providers.ToolCall{
								{
									ID: "call_001",
									Function: providers.FunctionCall{
										Arguments: `{"x":1}`,
									},
								},
							},
						},
					},
				},
			},
			// Chunk 3: Arguments for tool_b
			{
				Choices: []providers.ChunkChoice{
					{
						Delta: providers.ChunkDelta{
							ToolCalls: []providers.ToolCall{
								{
									ID: "call_002",
									Function: providers.FunctionCall{
										Arguments: `{"y":2}`,
									},
								},
							},
						},
						FinishReason: providers.FinishReasonToolCalls,
					},
				},
			},
			// Final response
			{
				Model: "test-model",
				Choices: []providers.ChunkChoice{
					{Delta: providers.ChunkDelta{Content: "Both tools executed"}},
				},
			},
		},
		finalResponses: []providers.ChatCompletion{
			{
				Model: "test-model",
				Choices: []providers.Choice{
					{Message: providers.Message{Content: "Complete"}},
				},
			},
		},
	}

	mockSession := &mockMCPSessionToolLoop{
		results: map[string]string{
			"tool_a": `result_a`,
			"tool_b": `result_b`,
		},
	}

	serverID := uuid.New()
	routing := map[string]mcpctrl.ToolRouting{
		"tool_a": {ServerID: serverID, ToolName: "tool_a"},
		"tool_b": {ServerID: serverID, ToolName: "tool_b"},
	}

	serverDefs := map[uuid.UUID]interface{}{
		serverID: &MockServerDef{ID: serverID},
	}

	mockFactory := &mockSessionFactoryToolLoop{session: mockSession}
	sse := &mockSSEWriter{}
	checker := &mockCheckerTool{allowed: true}

	params := StreamWithToolLoopParams{
		Provider:        provider,
		Params:          providers.CompletionParams{Model: "test-model", Messages: []providers.Message{}},
		SSE:             sse,
		SessionFactory:  mockFactory,
		ToolRouting:     routing,
		ServerDefs:      serverDefs,
		MaxIterations:   10,
		MaxToolTokens:   4000,
		Checker:         checker,
		UserID:          uuid.New(),
	}

	_, _, _, err := StreamWithToolLoop(ctx, params)
	require.NoError(t, err)

	// Should have invoked both tools correctly
	assert.Len(t, sse.toolCalls, 2)
	assert.Len(t, sse.toolResults, 2)

	// Verify both tool calls have correct data
	names := []string{sse.toolCalls[0]["name"].(string), sse.toolCalls[1]["name"].(string)}
	assert.Contains(t, names, "tool_a")
	assert.Contains(t, names, "tool_b")
}

// fragmentedMockProvider for testing fragmented streaming
type fragmentedMockProvider struct {
	chunks         []providers.ChatCompletionChunk
	finalResponses []providers.ChatCompletion
	chunkIndex     int
	respIndex      int
}

func (f *fragmentedMockProvider) Name() string {
	return "fragmented-mock"
}

func (f *fragmentedMockProvider) Completion(ctx context.Context, params providers.CompletionParams) (*providers.ChatCompletion, error) {
	if f.respIndex >= len(f.finalResponses) {
		return &providers.ChatCompletion{}, nil
	}
	resp := f.finalResponses[f.respIndex]
	f.respIndex++
	return &resp, nil
}

func (f *fragmentedMockProvider) CompletionStream(ctx context.Context, params providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	chunkChan := make(chan providers.ChatCompletionChunk, 20)
	errChan := make(chan error, 1)

	go func() {
		defer close(chunkChan)
		defer close(errChan)

		// First call: send fragmented tool-call chunks
		// Subsequent calls: send final response chunks
		if f.chunkIndex == 0 {
			// Send all predefined chunks (tool calls)
			for _, chunk := range f.chunks {
				chunkChan <- chunk
			}
			f.chunkIndex++
		} else {
			// Send final response after tool execution
			if f.respIndex < len(f.finalResponses) {
				resp := f.finalResponses[f.respIndex]
				f.respIndex++

				// Convert response to chunks
				if len(resp.Choices) > 0 {
					content := resp.Choices[0].Message.Content
					if strContent, ok := content.(string); ok {
						chunkChan <- providers.ChatCompletionChunk{
							Model: resp.Model,
							Choices: []providers.ChunkChoice{
								{Delta: providers.ChunkDelta{Content: strContent}},
							},
						}
					}
				}

				// Send usage
				if resp.Usage != nil {
					chunkChan <- providers.ChatCompletionChunk{
						Model: resp.Model,
						Usage: resp.Usage,
					}
				}
			}
		}

		errChan <- nil
	}()

	return chunkChan, errChan
}

func TestStreamWithToolLoop_ContinuationWithoutID(t *testing.T) {
	// Test that continuation chunks without an ID are merged correctly
	// (common in OpenAI-compatible streaming where only first chunk has ID)
	ctx := context.Background()

	provider := &fragmentedMockProvider{
		chunks: []providers.ChatCompletionChunk{
			// Chunk 1: ID, type, and partial name
			{
				Choices: []providers.ChunkChoice{
					{
						Delta: providers.ChunkDelta{
							ToolCalls: []providers.ToolCall{
								{
									ID:   "call_xyz",
									Type: "function",
									Function: providers.FunctionCall{
										Name: "echo_",
									},
								},
							},
						},
					},
				},
			},
			// Chunk 2: Continuation of name WITHOUT ID
			{
				Choices: []providers.ChunkChoice{
					{
						Delta: providers.ChunkDelta{
							ToolCalls: []providers.ToolCall{
								{
									Function: providers.FunctionCall{
										Name: "text",
									},
								},
							},
						},
					},
				},
			},
			// Chunk 3: Arguments WITHOUT ID
			{
				Choices: []providers.ChunkChoice{
					{
						Delta: providers.ChunkDelta{
							ToolCalls: []providers.ToolCall{
								{
									Function: providers.FunctionCall{
										Arguments: `{"input":"test"}`,
									},
								},
							},
						},
						FinishReason: providers.FinishReasonToolCalls,
					},
				},
			},
			// Final response
			{
				Model: "test-model",
				Choices: []providers.ChunkChoice{
					{Delta: providers.ChunkDelta{Content: "Result"}},
				},
			},
		},
		finalResponses: []providers.ChatCompletion{
			{
				Model: "test-model",
				Choices: []providers.Choice{
					{Message: providers.Message{Content: "Done"}},
				},
			},
		},
	}

	mockSession := &mockMCPSessionToolLoop{
		results: map[string]string{
			"echo_text": `test`,
		},
	}

	serverID := uuid.New()
	routing := map[string]mcpctrl.ToolRouting{
		"echo_text": {ServerID: serverID, ToolName: "echo_text"},
	}

	serverDefs := map[uuid.UUID]interface{}{
		serverID: &MockServerDef{ID: serverID},
	}

	mockFactory := &mockSessionFactoryToolLoop{session: mockSession}
	sse := &mockSSEWriter{}
	checker := &mockCheckerTool{allowed: true}

	params := StreamWithToolLoopParams{
		Provider:        provider,
		Params:          providers.CompletionParams{Model: "test-model", Messages: []providers.Message{}},
		SSE:             sse,
		SessionFactory:  mockFactory,
		ToolRouting:     routing,
		ServerDefs:      serverDefs,
		MaxIterations:   10,
		MaxToolTokens:   4000,
		Checker:         checker,
		UserID:          uuid.New(),
	}

	_, _, _, err := StreamWithToolLoop(ctx, params)
	require.NoError(t, err)

	// Should have assembled the continuation chunks correctly
	assert.Len(t, sse.toolCalls, 1)
	assert.Equal(t, "echo_text", sse.toolCalls[0]["name"], "tool name should be fully assembled from chunks with and without ID")
	assert.Equal(t, `{"input":"test"}`, sse.toolCalls[0]["arguments"], "arguments should be assembled from ID-less chunk")
}

func TestStreamWithToolLoop_PermissionDeniedAudit(t *testing.T) {
	// Test that permission-denied tool attempts emit audit events
	ctx := context.Background()

	provider := &mockProvider{
		responses: []providers.ChatCompletion{
			{
				Model: "test-model",
				Choices: []providers.Choice{
					{
						Message: providers.Message{
							ToolCalls: []providers.ToolCall{
								{
									ID:   "call_denied",
									Type: "function",
									Function: providers.FunctionCall{
										Name:      "denied_tool",
										Arguments: `{"param":"value"}`,
									},
								},
							},
						},
						FinishReason: providers.FinishReasonToolCalls,
					},
				},
			},
			{
				Model: "test-model",
				Choices: []providers.Choice{
					{Message: providers.Message{Content: "Tool was denied"}},
				},
				Usage: &providers.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
			},
		},
	}

	mockSession := &mockMCPSessionToolLoop{results: map[string]string{}}
	mockFactory := &mockSessionFactoryToolLoop{session: mockSession}
	sse := &mockSSEWriter{}

	// Checker denies access
	checker := &mockCheckerTool{allowed: false}

	serverID := uuid.New()
	routing := map[string]mcpctrl.ToolRouting{
		"denied_tool": {
			ServerID:   serverID,
			ToolName:   "denied_tool",
			ServerName: "Denied Server",
		},
	}

	serverDefs := map[uuid.UUID]interface{}{
		serverID: &MockServerDef{ID: serverID, Name: "Denied Server"},
	}

	mockAudit := &mockAuditLogger{}
	userID := uuid.New()

	params := StreamWithToolLoopParams{
		Provider:        provider,
		Params:          providers.CompletionParams{Model: "test-model", Messages: []providers.Message{}},
		SSE:             sse,
		SessionFactory:  mockFactory,
		ToolRouting:     routing,
		ServerDefs:      serverDefs,
		MaxIterations:   10,
		MaxToolTokens:   4000,
		Checker:         checker,
		UserID:          userID,
		AuditLog:        mockAudit,
		SubjectType:     "user",
		SubjectID:       userID.String(),
	}

	content, _, _, err := StreamWithToolLoop(ctx, params)
	require.NoError(t, err)
	assert.Contains(t, content, "denied")

	// Should have one denied tool attempt
	assert.Len(t, sse.toolResults, 1)
	assert.Equal(t, "Error: permission denied", sse.toolResults[0]["content"])

	// Should have logged one audit event for the denied attempt
	assert.Len(t, mockAudit.events, 1, "should have one audit event for denied attempt")

	auditEvent := mockAudit.events[0]
	assert.Equal(t, "mcp.tool_call", auditEvent.Action)
	assert.Equal(t, "mcp_server", auditEvent.ResourceType)
	assert.Equal(t, serverID.String(), auditEvent.ResourceID)
	assert.Equal(t, "user", auditEvent.ActorType)
	assert.Equal(t, userID.String(), auditEvent.ActorID)

	// Verify detail contains denial information
	detail, ok := auditEvent.Detail.(map[string]interface{})
	require.True(t, ok, "audit event detail should be a map")
	assert.Equal(t, serverID.String(), detail["server_id"])
	assert.Equal(t, "Denied Server", detail["server_name"])
	assert.Equal(t, "denied_tool", detail["tool_name"])
	assert.Equal(t, false, detail["success"])
	assert.Equal(t, true, detail["permission_denied"])
}

func TestStreamWithToolLoop_UsesPrincipalSubjectType(t *testing.T) {
	ctx := context.Background()

	// Service account principal
	saID := uuid.New()
	principal := &auth.PrincipalContext{
		PrincipalType:    auth.PrincipalServiceAccount,
		PrincipalID:      "client-automation-bot",
		AuthMethod:       auth.AuthMethodClientCredential,
		ServiceAccountID: &saID,
		KeycloakClientID: stringPtr("client-automation-bot"),
	}
	ctx = auth.WithPrincipal(ctx, principal)

	provider := &mockProvider{
		responses: []providers.ChatCompletion{
			{
				Model: "test-model",
				Choices: []providers.Choice{
					{
						Message: providers.Message{
							ToolCalls: []providers.ToolCall{
								{
									ID: "call_456",
									Function: providers.FunctionCall{
										Name:      "list_files",
										Arguments: `{"path":"/data"}`,
									},
								},
							},
						},
						FinishReason: providers.FinishReasonToolCalls,
					},
				},
			},
			{
				Model: "test-model",
				Choices: []providers.Choice{
					{Message: providers.Message{Content: "Found 3 files"}},
				},
				Usage: &providers.Usage{PromptTokens: 40, CompletionTokens: 10, TotalTokens: 50},
			},
		},
	}

	mockSession := &mockMCPSessionToolLoop{
		results: map[string]string{
			"list_files": `["file1.txt", "file2.txt", "file3.txt"]`,
		},
	}

	mockFactory := &mockSessionFactoryToolLoop{
		session: mockSession,
	}

	sse := &mockSSEWriter{}
	checker := &mockCheckerTool{allowed: true}

	serverID := uuid.New()
	routing := map[string]mcpctrl.ToolRouting{
		"list_files": {
			ServerID:   serverID,
			ToolName:   "list_files",
			ServerName: "File API",
		},
	}

	serverDefs := map[uuid.UUID]interface{}{
		serverID: &MockServerDef{ID: serverID, Name: "File API", EndpointURL: "http://test"},
	}

	mockAudit := &mockAuditLogger{}

	params := StreamWithToolLoopParams{
		Provider:         provider,
		Params:           providers.CompletionParams{Model: "test-model", Messages: []providers.Message{}},
		SSE:              sse,
		SessionFactory:   mockFactory,
		ToolRouting:      routing,
		ServerDefs:       serverDefs,
		UserAccessToken:  "test-token",
		MaxIterations:    10,
		MaxToolTokens:    4000,
		Checker:          checker,
		UserID:           saID, // Service account ID
		AuditLog:         mockAudit,
	}

	_, _, _, err := StreamWithToolLoop(ctx, params)
	require.NoError(t, err)

	// Verify checker was called with service_account subject type (not hardcoded "user")
	require.NotNil(t, checker.lastCheckReq, "Checker should have been called")
	assert.Equal(t, "service_account", checker.lastCheckReq.SubjectType, "Should use service_account from PrincipalContext")
	assert.Equal(t, saID.String(), checker.lastCheckReq.SubjectID, "Should use ServiceAccountID from PrincipalContext")
}

func TestStreamWithToolLoop_SubjectTypeOverride(t *testing.T) {
	ctx := context.Background()

	// No principal in context (automated run)
	provider := &mockProvider{
		responses: []providers.ChatCompletion{
			{
				Model: "test-model",
				Choices: []providers.Choice{
					{
						Message: providers.Message{
							ToolCalls: []providers.ToolCall{
								{
									ID: "call_789",
									Function: providers.FunctionCall{
										Name:      "send_email",
										Arguments: `{"to":"test@example.com"}`,
									},
								},
							},
						},
						FinishReason: providers.FinishReasonToolCalls,
					},
				},
			},
			{
				Model: "test-model",
				Choices: []providers.Choice{
					{Message: providers.Message{Content: "Email sent"}},
				},
				Usage: &providers.Usage{PromptTokens: 20, CompletionTokens: 5, TotalTokens: 25},
			},
		},
	}

	mockSession := &mockMCPSessionToolLoop{
		results: map[string]string{
			"send_email": `{"sent": true}`,
		},
	}

	mockFactory := &mockSessionFactoryToolLoop{
		session: mockSession,
	}

	sse := &mockSSEWriter{}
	checker := &mockCheckerTool{allowed: true}

	serverID := uuid.New()
	routing := map[string]mcpctrl.ToolRouting{
		"send_email": {
			ServerID:   serverID,
			ToolName:   "send_email",
			ServerName: "Email API",
		},
	}

	serverDefs := map[uuid.UUID]interface{}{
		serverID: &MockServerDef{ID: serverID, Name: "Email API", EndpointURL: "http://test"},
	}

	wsID := uuid.New()

	params := StreamWithToolLoopParams{
		Provider:         provider,
		Params:           providers.CompletionParams{Model: "test-model", Messages: []providers.Message{}},
		SSE:              sse,
		SessionFactory:   mockFactory,
		ToolRouting:      routing,
		ServerDefs:       serverDefs,
		UserAccessToken:  "",
		MaxIterations:    10,
		MaxToolTokens:    4000,
		Checker:          checker,
		UserID:           uuid.Nil,
		AuditLog:         nil,
		SubjectType:      "workspace", // Override for automated run
		SubjectID:        wsID.String(),
	}

	_, _, _, err := StreamWithToolLoop(ctx, params)
	require.NoError(t, err)

	// Verify checker was called with workspace subject type (override, not derived from principal)
	require.NotNil(t, checker.lastCheckReq, "Checker should have been called")
	assert.Equal(t, "workspace", checker.lastCheckReq.SubjectType, "Should use SubjectType override")
	assert.Equal(t, wsID.String(), checker.lastCheckReq.SubjectID, "Should use SubjectID override")
}

func stringPtr(s string) *string {
	return &s
}
