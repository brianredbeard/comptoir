package openai

import (
	"encoding/json"
	"testing"

	"github.com/mozilla-ai/any-llm-go/providers"
)

func TestResponseRequest_JSONTags(t *testing.T) {
	// Verify max_output_tokens wire field (not max_tokens)
	reqJSON := `{
		"model": "gpt-4",
		"input": "test",
		"max_output_tokens": 100,
		"temperature": 0.7,
		"stream": true
	}`

	var req ResponseRequest
	if err := json.Unmarshal([]byte(reqJSON), &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if req.Model != "gpt-4" {
		t.Errorf("Model: got %q, want gpt-4", req.Model)
	}
	if req.MaxOutputTokens == nil || *req.MaxOutputTokens != 100 {
		t.Errorf("MaxOutputTokens: got %v, want 100", req.MaxOutputTokens)
	}
	if req.Temperature == nil || *req.Temperature != 0.7 {
		t.Errorf("Temperature: got %v, want 0.7", req.Temperature)
	}
	if !req.Stream {
		t.Error("Stream: got false, want true")
	}
}

func TestToCompletionParams_StringInput(t *testing.T) {
	req := ResponseRequest{
		Model: "gpt-4",
		Input: "Hello world",
	}

	params, conversationItems, err := req.ToCompletionParams()
	if err != nil {
		t.Fatalf("ToCompletionParams: %v", err)
	}

	if params.Model != "gpt-4" {
		t.Errorf("Model: got %q, want gpt-4", params.Model)
	}

	// Should have 1 message (user)
	if len(params.Messages) != 1 {
		t.Fatalf("Messages length: got %d, want 1", len(params.Messages))
	}

	if params.Messages[0].Role != providers.RoleUser {
		t.Errorf("Message role: got %q, want user", params.Messages[0].Role)
	}
	if params.Messages[0].Content != "Hello world" {
		t.Errorf("Message content: got %q, want 'Hello world'", params.Messages[0].Content)
	}

	// ConversationItems should match (no system message)
	if len(conversationItems) != 1 {
		t.Errorf("ConversationItems: got %d, want 1", len(conversationItems))
	}
}

func TestToCompletionParams_WithInstructions(t *testing.T) {
	req := ResponseRequest{
		Model:        "gpt-4",
		Input:        "Hello",
		Instructions: "Be concise",
	}

	params, conversationItems, err := req.ToCompletionParams()
	if err != nil {
		t.Fatalf("ToCompletionParams: %v", err)
	}

	// Should have 2 messages: system (instructions) + user
	if len(params.Messages) != 2 {
		t.Fatalf("Messages length: got %d, want 2", len(params.Messages))
	}

	if params.Messages[0].Role != providers.RoleSystem {
		t.Errorf("First message role: got %q, want system", params.Messages[0].Role)
	}
	if params.Messages[0].Content != "Be concise" {
		t.Errorf("Instructions content: got %q, want 'Be concise'", params.Messages[0].Content)
	}

	if params.Messages[1].Role != providers.RoleUser {
		t.Errorf("Second message role: got %q, want user", params.Messages[1].Role)
	}

	// ConversationItems should have only the user message (no system)
	if len(conversationItems) != 1 {
		t.Errorf("ConversationItems: got %d, want 1 (no system message)", len(conversationItems))
	}
	if conversationItems[0].Role != providers.RoleUser {
		t.Errorf("ConversationItems[0] role: got %q, want user", conversationItems[0].Role)
	}
}

func TestToCompletionParams_MaxOutputTokens(t *testing.T) {
	maxTokens := 150
	req := ResponseRequest{
		Model:           "gpt-4",
		Input:           "test",
		MaxOutputTokens: &maxTokens,
	}

	params, _, err := req.ToCompletionParams()
	if err != nil {
		t.Fatalf("ToCompletionParams: %v", err)
	}

	if params.MaxTokens == nil || *params.MaxTokens != 150 {
		t.Errorf("MaxTokens: got %v, want 150", params.MaxTokens)
	}
}

func TestToCompletionParams_MessageArrayInput(t *testing.T) {
	req := ResponseRequest{
		Model: "gpt-4",
		Input: []InputItem{
			{
				Type: "message",
				Role: "user",
				Content: []InputContent{
					{Type: "input_text", Text: "Hello"},
				},
			},
		},
	}

	params, conversationItems, err := req.ToCompletionParams()
	if err != nil {
		t.Fatalf("ToCompletionParams: %v", err)
	}

	if len(params.Messages) != 1 {
		t.Fatalf("Messages length: got %d, want 1", len(params.Messages))
	}

	if params.Messages[0].Role != providers.RoleUser {
		t.Errorf("Role: got %q, want user", params.Messages[0].Role)
	}
	if params.Messages[0].Content != "Hello" {
		t.Errorf("Content: got %q, want 'Hello'", params.Messages[0].Content)
	}

	if len(conversationItems) != 1 {
		t.Errorf("ConversationItems: got %d, want 1", len(conversationItems))
	}
}

func TestToCompletionParams_FunctionCallOutput(t *testing.T) {
	req := ResponseRequest{
		Model: "gpt-4",
		Input: []InputItem{
			{
				Type:   "function_call_output",
				CallID: "call_123",
				Output: `{"result": "success"}`,
			},
		},
	}

	params, conversationItems, err := req.ToCompletionParams()
	if err != nil {
		t.Fatalf("ToCompletionParams: %v", err)
	}

	if len(params.Messages) != 1 {
		t.Fatalf("Messages length: got %d, want 1", len(params.Messages))
	}

	if params.Messages[0].Role != providers.RoleTool {
		t.Errorf("Role: got %q, want tool", params.Messages[0].Role)
	}
	if params.Messages[0].ToolCallID != "call_123" {
		t.Errorf("ToolCallID: got %q, want call_123", params.Messages[0].ToolCallID)
	}
	if params.Messages[0].Content != `{"result": "success"}` {
		t.Errorf("Content: got %q", params.Messages[0].Content)
	}

	if len(conversationItems) != 1 {
		t.Errorf("ConversationItems: got %d, want 1", len(conversationItems))
	}
}

func TestFromChatCompletion_TextOnly(t *testing.T) {
	completion := &providers.ChatCompletion{
		ID:      "chatcmpl-123",
		Object:  "chat.completion",
		Created: 1234567890,
		Model:   "gpt-4",
		Choices: []providers.Choice{
			{
				Index: 0,
				Message: providers.Message{
					Role:    providers.RoleAssistant,
					Content: "Hello back!",
				},
				FinishReason: providers.FinishReasonStop,
			},
		},
		Usage: &providers.Usage{
			PromptTokens:     10,
			CompletionTokens: 5,
			TotalTokens:      15,
		},
	}

	resp := FromChatCompletion(completion)

	if resp.Object != "response" {
		t.Errorf("Object: got %q, want response", resp.Object)
	}
	if resp.Status != "completed" {
		t.Errorf("Status: got %q, want completed", resp.Status)
	}
	if resp.Model != "gpt-4" {
		t.Errorf("Model: got %q, want gpt-4", resp.Model)
	}

	// Should have 1 output item (message)
	if len(resp.Output) != 1 {
		t.Fatalf("Output length: got %d, want 1", len(resp.Output))
	}

	if resp.Output[0].Type != "message" {
		t.Errorf("Output[0] type: got %q, want message", resp.Output[0].Type)
	}
	if resp.Output[0].Role != "assistant" {
		t.Errorf("Output[0] role: got %q, want assistant", resp.Output[0].Role)
	}
	if len(resp.Output[0].Content) != 1 {
		t.Fatalf("Content parts: got %d, want 1", len(resp.Output[0].Content))
	}
	if resp.Output[0].Content[0].Type != "output_text" {
		t.Errorf("Content type: got %q, want output_text", resp.Output[0].Content[0].Type)
	}
	if resp.Output[0].Content[0].Text != "Hello back!" {
		t.Errorf("Content text: got %q, want 'Hello back!'", resp.Output[0].Content[0].Text)
	}

	// Check usage
	if resp.Usage == nil {
		t.Fatal("Usage is nil")
	}
	if resp.Usage.InputTokens != 10 {
		t.Errorf("InputTokens: got %d, want 10", resp.Usage.InputTokens)
	}
	if resp.Usage.OutputTokens != 5 {
		t.Errorf("OutputTokens: got %d, want 5", resp.Usage.OutputTokens)
	}
	if resp.Usage.TotalTokens != 15 {
		t.Errorf("TotalTokens: got %d, want 15", resp.Usage.TotalTokens)
	}
}

func TestFromChatCompletion_WithToolCalls(t *testing.T) {
	completion := &providers.ChatCompletion{
		ID:      "chatcmpl-456",
		Object:  "chat.completion",
		Created: 1234567890,
		Model:   "gpt-4",
		Choices: []providers.Choice{
			{
				Index: 0,
				Message: providers.Message{
					Role:    providers.RoleAssistant,
					Content: "Let me help with that",
					ToolCalls: []providers.ToolCall{
						{
							ID:   "call_abc",
							Type: "function",
							Function: providers.FunctionCall{
								Name:      "get_weather",
								Arguments: `{"city":"NYC"}`,
							},
						},
					},
				},
				FinishReason: providers.FinishReasonToolCalls,
			},
		},
		Usage: &providers.Usage{
			PromptTokens:     20,
			CompletionTokens: 15,
			TotalTokens:      35,
		},
	}

	resp := FromChatCompletion(completion)

	// Should have 2 output items: message + function_call
	if len(resp.Output) != 2 {
		t.Fatalf("Output length: got %d, want 2 (message + function_call)", len(resp.Output))
	}

	// First item: message with text
	if resp.Output[0].Type != "message" {
		t.Errorf("Output[0] type: got %q, want message", resp.Output[0].Type)
	}
	if resp.Output[0].Content[0].Text != "Let me help with that" {
		t.Errorf("Output[0] text: got %q", resp.Output[0].Content[0].Text)
	}

	// Second item: function_call
	if resp.Output[1].Type != "function_call" {
		t.Errorf("Output[1] type: got %q, want function_call", resp.Output[1].Type)
	}
	if resp.Output[1].CallID != "call_abc" {
		t.Errorf("CallID: got %q, want call_abc", resp.Output[1].CallID)
	}
	if resp.Output[1].Name != "get_weather" {
		t.Errorf("Name: got %q, want get_weather", resp.Output[1].Name)
	}
	if resp.Output[1].Arguments != `{"city":"NYC"}` {
		t.Errorf("Arguments: got %q", resp.Output[1].Arguments)
	}
	if resp.Output[1].Status != "completed" {
		t.Errorf("Status: got %q, want completed", resp.Output[1].Status)
	}
}

func TestRoundTrip_InputToCompletionToResponse(t *testing.T) {
	// Start with ResponseRequest
	temp := 0.8
	maxTokens := 200
	req := ResponseRequest{
		Model:           "gpt-4",
		Input:           "What is 2+2?",
		Instructions:    "Be precise",
		Temperature:     &temp,
		MaxOutputTokens: &maxTokens,
	}

	// Convert to CompletionParams
	params, conversationItems, err := req.ToCompletionParams()
	if err != nil {
		t.Fatalf("ToCompletionParams: %v", err)
	}

	// Verify translation
	if params.Model != "gpt-4" {
		t.Errorf("Model: got %q, want gpt-4", params.Model)
	}
	if params.MaxTokens == nil || *params.MaxTokens != 200 {
		t.Errorf("MaxTokens: got %v, want 200", params.MaxTokens)
	}
	if params.Temperature == nil || *params.Temperature != 0.8 {
		t.Errorf("Temperature: got %v, want 0.8", params.Temperature)
	}

	// Should have system + user messages
	if len(params.Messages) != 2 {
		t.Fatalf("Messages: got %d, want 2 (system + user)", len(params.Messages))
	}
	if params.Messages[0].Role != providers.RoleSystem {
		t.Errorf("Messages[0] role: got %q, want system", params.Messages[0].Role)
	}
	if params.Messages[1].Role != providers.RoleUser {
		t.Errorf("Messages[1] role: got %q, want user", params.Messages[1].Role)
	}

	// ConversationItems should have only user message (no system)
	if len(conversationItems) != 1 {
		t.Errorf("ConversationItems: got %d, want 1 (no system)", len(conversationItems))
	}
	if conversationItems[0].Role != providers.RoleUser {
		t.Errorf("ConversationItems[0] role: got %q, want user", conversationItems[0].Role)
	}

	// Simulate provider response
	mockCompletion := &providers.ChatCompletion{
		ID:      "chatcmpl-test",
		Object:  "chat.completion",
		Created: 1234567890,
		Model:   "gpt-4",
		Choices: []providers.Choice{
			{
				Index: 0,
				Message: providers.Message{
					Role:    providers.RoleAssistant,
					Content: "The answer is 4",
				},
				FinishReason: providers.FinishReasonStop,
			},
		},
		Usage: &providers.Usage{
			PromptTokens:     15,
			CompletionTokens: 8,
			TotalTokens:      23,
		},
	}

	// Convert to Response
	resp := FromChatCompletion(mockCompletion)

	if resp.Object != "response" {
		t.Errorf("Response object: got %q, want response", resp.Object)
	}
	if resp.Status != "completed" {
		t.Errorf("Response status: got %q, want completed", resp.Status)
	}
	if len(resp.Output) != 1 {
		t.Fatalf("Output: got %d items, want 1", len(resp.Output))
	}
	if resp.Output[0].Type != "message" {
		t.Errorf("Output type: got %q, want message", resp.Output[0].Type)
	}
}

func TestToCompletionParams_EmptyInput(t *testing.T) {
	req := ResponseRequest{
		Model: "gpt-4",
		Input: "",
	}

	_, _, err := req.ToCompletionParams()
	if err == nil {
		t.Fatal("expected error for empty string input, got nil")
	}
}

func TestToCompletionParams_EmptyMessageArray(t *testing.T) {
	req := ResponseRequest{
		Model: "gpt-4",
		Input: []InputItem{},
	}

	_, _, err := req.ToCompletionParams()
	if err == nil {
		t.Fatal("expected error for empty input array, got nil")
	}
}

func TestToCompletionParams_UnknownInputItemType(t *testing.T) {
	req := ResponseRequest{
		Model: "gpt-4",
		Input: []InputItem{
			{
				Type: "unknown_type",
			},
		},
	}

	_, _, err := req.ToCompletionParams()
	if err == nil {
		t.Fatal("expected error for unknown input item type, got nil")
	}
}

func TestFromChatCompletion_NilUsage(t *testing.T) {
	completion := &providers.ChatCompletion{
		ID:      "chatcmpl-nousage",
		Object:  "chat.completion",
		Created: 1234567890,
		Model:   "gpt-4",
		Choices: []providers.Choice{
			{
				Message: providers.Message{
					Role:    providers.RoleAssistant,
					Content: "Response",
				},
			},
		},
		Usage: nil,
	}

	resp := FromChatCompletion(completion)

	if resp.Usage != nil {
		t.Errorf("Usage: got %v, want nil", resp.Usage)
	}
}

func TestFromChatCompletion_ContentPartsArray(t *testing.T) {
	completion := &providers.ChatCompletion{
		ID:      "chatcmpl-parts",
		Object:  "chat.completion",
		Created: 1234567890,
		Model:   "gpt-4",
		Choices: []providers.Choice{
			{
				Message: providers.Message{
					Role: providers.RoleAssistant,
					Content: []any{
						map[string]any{"type": "text", "text": "First part"},
						map[string]any{"type": "text", "text": "Second part"},
					},
				},
			},
		},
	}

	resp := FromChatCompletion(completion)

	if len(resp.Output) != 1 {
		t.Fatalf("Output length: got %d, want 1", len(resp.Output))
	}

	if resp.Output[0].Type != "message" {
		t.Errorf("Output type: got %q, want message", resp.Output[0].Type)
	}

	expectedText := "First part\nSecond part"
	if resp.Output[0].Content[0].Text != expectedText {
		t.Errorf("Content text: got %q, want %q", resp.Output[0].Content[0].Text, expectedText)
	}
}

func TestFromChatCompletion_EmptyContent(t *testing.T) {
	completion := &providers.ChatCompletion{
		ID:      "chatcmpl-empty",
		Object:  "chat.completion",
		Created: 1234567890,
		Model:   "gpt-4",
		Choices: []providers.Choice{
			{
				Message: providers.Message{
					Role:    providers.RoleAssistant,
					Content: "",
				},
			},
		},
	}

	resp := FromChatCompletion(completion)

	// Should have 0 or 1 output items depending on implementation
	// If Content is empty but present, could be empty message or omitted
	// Let the implementation decide — test just verifies it doesn't panic
	if resp.Object != "response" {
		t.Errorf("Object: got %q, want response", resp.Object)
	}
}

func TestToCompletionParams_UnsupportedContentType(t *testing.T) {
	req := ResponseRequest{
		Model: "gpt-4",
		Input: []InputItem{
			{
				Type: "message",
				Role: "user",
				Content: []InputContent{
					{Type: "input_image", Text: "base64data"},
				},
			},
		},
	}

	_, _, err := req.ToCompletionParams()
	if err == nil {
		t.Fatal("expected error for unsupported content type 'input_image', got nil")
	}
	if !contains(err.Error(), "unsupported") && !contains(err.Error(), "content type") {
		t.Errorf("error message should mention unsupported content type, got: %v", err)
	}
}

func TestFromChatCompletion_ZeroCreatedFallback(t *testing.T) {
	completion := &providers.ChatCompletion{
		ID:      "chatcmpl-nocreated",
		Object:  "chat.completion",
		Created: 0, // Provider didn't set timestamp
		Model:   "gpt-4",
		Choices: []providers.Choice{
			{
				Message: providers.Message{
					Role:    providers.RoleAssistant,
					Content: "Response",
				},
			},
		},
	}

	resp := FromChatCompletion(completion)

	// Must not copy zero value — should fallback to current time
	if resp.Created == 0 {
		t.Error("Created: got 0, want non-zero timestamp (should fallback to time.Now())")
	}
	if resp.Created < 1700000000 {
		t.Errorf("Created: got %d, want reasonable timestamp (>= 2023)", resp.Created)
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > len(substr) && (s[:len(substr)] == substr || s[len(s)-len(substr):] == substr || containsInner(s, substr)))
}

func containsInner(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
