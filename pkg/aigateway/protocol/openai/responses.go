package openai

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
)

// ResponseRequest represents a request to the /openai/v1/responses endpoint.
type ResponseRequest struct {
	Model              string           `json:"model"`
	Input              any              `json:"input"` // string or []InputItem
	Instructions       string           `json:"instructions,omitempty"`
	MaxOutputTokens    *int             `json:"max_output_tokens,omitempty"`
	Temperature        *float64         `json:"temperature,omitempty"`
	TopP               *float64         `json:"top_p,omitempty"`
	Tools              []providers.Tool `json:"tools,omitempty"`
	ToolChoice         any              `json:"tool_choice,omitempty"`
	Stream             bool             `json:"stream,omitempty"`
	PreviousResponseID string           `json:"previous_response_id,omitempty"`
}

// InputItem represents an input item in a ResponseRequest.
// Type can be "message" or "function_call_output".
type InputItem struct {
	Type    string         `json:"type"`
	Role    string         `json:"role,omitempty"`    // for type="message"
	Content []InputContent `json:"content,omitempty"` // for type="message"
	CallID  string         `json:"call_id,omitempty"` // for type="function_call_output"
	Output  string         `json:"output,omitempty"`  // for type="function_call_output"
}

// InputContent represents content in an input message item.
type InputContent struct {
	Type string `json:"type"` // "input_text"
	Text string `json:"text"`
}

// Response represents the response from /openai/v1/responses.
type Response struct {
	ID      string         `json:"id"`
	Object  string         `json:"object"`
	Status  string         `json:"status"` // "in_progress", "completed", "failed", "incomplete"
	Model   string         `json:"model"`
	Output  []OutputItem   `json:"output"`
	Usage   *ResponseUsage `json:"usage,omitempty"`
	Created int64          `json:"created"`
}

// OutputItem represents an output item in a Response.
// Type can be "message" or "function_call".
type OutputItem struct {
	// Common fields
	Type   string `json:"type"`
	ID     string `json:"id"`
	Index  int    `json:"index"`
	Status string `json:"status,omitempty"`

	// For type="message"
	Role    string          `json:"role,omitempty"`
	Content []OutputContent `json:"content,omitempty"`

	// For type="function_call"
	CallID    string `json:"call_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

// OutputContent represents content in an output message item.
type OutputContent struct {
	Type string `json:"type"` // "output_text"
	Text string `json:"text"`
}

// ResponseUsage represents token usage in a Response.
type ResponseUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	TotalTokens  int `json:"total_tokens"`
}

// ToCompletionParams converts a ResponseRequest to providers.CompletionParams.
// Returns the params AND the conversation items (messages without system/instructions).
// Conversation items are used for storage in ResponseStore (for chaining).
func (req *ResponseRequest) ToCompletionParams() (providers.CompletionParams, []providers.Message, error) {
	// Validate input
	if req.Input == nil {
		return providers.CompletionParams{}, nil, errors.New("input is required")
	}

	// Build conversation items (NO system message)
	var conversationItems []providers.Message

	// Handle string input
	if inputStr, ok := req.Input.(string); ok {
		if inputStr == "" {
			return providers.CompletionParams{}, nil, errors.New("input string must be non-empty")
		}
		conversationItems = append(conversationItems, providers.Message{
			Role:    providers.RoleUser,
			Content: inputStr,
		})
	} else {
		// Handle array input
		inputBytes, err := json.Marshal(req.Input)
		if err != nil {
			return providers.CompletionParams{}, nil, fmt.Errorf("marshal input: %w", err)
		}

		var items []InputItem
		if err := json.Unmarshal(inputBytes, &items); err != nil {
			return providers.CompletionParams{}, nil, fmt.Errorf("unmarshal input items: %w", err)
		}

		if len(items) == 0 {
			return providers.CompletionParams{}, nil, errors.New("input array must be non-empty")
		}

		for _, item := range items {
			switch item.Type {
			case "message":
				// Extract and concatenate all text from content parts
				var textParts []string
				for _, c := range item.Content {
					if c.Type == "input_text" && c.Text != "" {
						textParts = append(textParts, c.Text)
					} else if c.Type != "input_text" {
						return providers.CompletionParams{}, nil, fmt.Errorf("unsupported content type: %s", c.Type)
					}
				}
				// Join with newline if multiple parts
				textContent := ""
				if len(textParts) > 0 {
					textContent = textParts[0]
					for i := 1; i < len(textParts); i++ {
						textContent += "\n" + textParts[i]
					}
				}
				conversationItems = append(conversationItems, providers.Message{
					Role:    item.Role,
					Content: textContent,
				})
			case "function_call_output":
				conversationItems = append(conversationItems, providers.Message{
					Role:       providers.RoleTool,
					Content:    item.Output,
					ToolCallID: item.CallID,
				})
			default:
				return providers.CompletionParams{}, nil, fmt.Errorf("unknown input item type: %s", item.Type)
			}
		}
	}

	// Build final messages array for CompletionParams (includes system message if present)
	var finalMessages []providers.Message

	// Prepend instructions as system message (transient — not stored)
	if req.Instructions != "" {
		finalMessages = append(finalMessages, providers.Message{
			Role:    providers.RoleSystem,
			Content: req.Instructions,
		})
	}

	// Append conversation items
	finalMessages = append(finalMessages, conversationItems...)

	// Build CompletionParams
	params := providers.CompletionParams{
		Model:       req.Model,
		Messages:    finalMessages,
		MaxTokens:   req.MaxOutputTokens,
		Temperature: req.Temperature,
		TopP:        req.TopP,
		Tools:       req.Tools,
		ToolChoice:  req.ToolChoice,
		Stream:      req.Stream,
	}

	return params, conversationItems, nil
}

// FromChatCompletion converts a providers.ChatCompletion to a Response.
func FromChatCompletion(completion *providers.ChatCompletion) *Response {
	// Fallback to current time if provider didn't set timestamp
	created := completion.Created
	if created == 0 {
		created = time.Now().Unix()
	}

	resp := &Response{
		ID:      "resp_" + uuid.New().String(),
		Object:  "response",
		Status:  "completed",
		Model:   completion.Model,
		Created: created,
		Output:  []OutputItem{},
	}

	// Map usage
	if completion.Usage != nil {
		resp.Usage = &ResponseUsage{
			InputTokens:  completion.Usage.PromptTokens,
			OutputTokens: completion.Usage.CompletionTokens,
			TotalTokens:  completion.Usage.TotalTokens,
		}
	}

	// Extract output items from first choice
	if len(completion.Choices) > 0 {
		choice := completion.Choices[0]
		msg := choice.Message

		// Add message output item if content present
		// Handle string, []any (content parts), and nil
		var textContent string
		switch c := msg.Content.(type) {
		case string:
			textContent = c
		case []any:
			// Content parts array — extract text from each part map
			// Typical shape: [{"type":"text","text":"..."},...]
			var textParts []string
			for _, part := range c {
				if m, ok := part.(map[string]any); ok {
					if text, ok := m["text"].(string); ok && text != "" {
						textParts = append(textParts, text)
					}
				}
			}
			if len(textParts) > 0 {
				textContent = textParts[0]
				for i := 1; i < len(textParts); i++ {
					textContent += "\n" + textParts[i]
				}
			}
		case nil:
			textContent = ""
		}

		if textContent != "" {
			resp.Output = append(resp.Output, OutputItem{
				Type:  "message",
				ID:    "msg_" + uuid.New().String(),
				Index: len(resp.Output),
				Role:  "assistant",
				Content: []OutputContent{
					{
						Type: "output_text",
						Text: textContent,
					},
				},
				Status: "completed",
			})
		}

		// Add function_call items for each tool call
		for _, tc := range msg.ToolCalls {
			resp.Output = append(resp.Output, OutputItem{
				Type:      "function_call",
				ID:        "fc_" + uuid.New().String(),
				Index:     len(resp.Output),
				CallID:    tc.ID,
				Name:      tc.Function.Name,
				Arguments: tc.Function.Arguments,
				Status:    "completed",
			})
		}
	}

	return resp
}

// Streaming event types for Responses API SSE

// ResponseCreatedEvent is emitted when a response stream starts.
type ResponseCreatedEvent struct {
	Response *Response `json:"response"`
}

// OutputItemAddedEvent is emitted when a new output item begins.
type OutputItemAddedEvent struct {
	Item *OutputItem `json:"item"`
}

// ContentPartAddedEvent is emitted when a content part is added.
type ContentPartAddedEvent struct {
	Part *OutputContent `json:"part"`
}

// OutputTextDeltaEvent is emitted for each text delta in streaming.
type OutputTextDeltaEvent struct {
	Delta string `json:"delta"`
}

// OutputTextDoneEvent is emitted when text output completes.
type OutputTextDoneEvent struct {
	Text string `json:"text"`
}

// ContentPartDoneEvent is emitted when a content part completes.
type ContentPartDoneEvent struct {
	Part *OutputContent `json:"part"`
}

// OutputItemDoneEvent is emitted when an output item completes.
type OutputItemDoneEvent struct {
	Item *OutputItem `json:"item"`
}

// ResponseCompletedEvent is emitted when the entire response completes successfully.
type ResponseCompletedEvent struct {
	Response *Response `json:"response"`
}

// ResponseFailedEvent is emitted when the response fails.
type ResponseFailedEvent struct {
	Response *Response `json:"response"`
	Error    string    `json:"error"`
}
