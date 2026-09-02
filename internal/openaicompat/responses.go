package openaicompat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	oaiproto "github.com/redhat/chatplatform/pkg/aigateway/protocol/openai"
	"github.com/redhat/chatplatform/pkg/aigateway/tools"
)

// HandleResponses handles POST /openai/v1/responses
// Implements the OpenAI Responses API on top of the shared gateway kernel.
func (h *Handler) HandleResponses(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxCompletionBodyBytes)
	var req oaiproto.ResponseRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		oaiproto.WriteError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	// Validate request
	if req.Model == "" {
		oaiproto.WriteError(w, http.StatusBadRequest, "model is required")
		return
	}

	if req.Input == nil {
		oaiproto.WriteError(w, http.StatusBadRequest, "input is required")
		return
	}

	// Validate input based on type
	if inputStr, ok := req.Input.(string); ok {
		if inputStr == "" {
			oaiproto.WriteError(w, http.StatusBadRequest, "input string must be non-empty")
			return
		}
	} else {
		// Input is array — will be validated in ToCompletionParams
		// (checks non-empty, known types)
	}

	ctx := r.Context()

	// Extract principal and workspace ID
	principal, workspaceID, err := extractPrincipal(r)
	if err != nil {
		if err.Error() == "not authenticated" || err.Error() == "principal has no ID" {
			oaiproto.WriteError(w, http.StatusUnauthorized, err.Error())
		} else {
			oaiproto.WriteError(w, http.StatusBadRequest, err.Error())
		}
		return
	}

	// Resolve conversation chain if previous_response_id present
	var history []providers.Message
	if req.PreviousResponseID != "" {
		if h.responseStore == nil {
			oaiproto.WriteError(w, http.StatusBadRequest, "conversation chaining not available (no response store configured)")
			return
		}

		// Build workspace ID string for scoping (empty if nil)
		wsIDStr := ""
		if workspaceID != nil {
			wsIDStr = workspaceID.String()
		}

		stored, err := h.responseStore.Get(req.PreviousResponseID, principal.ID.String(), wsIDStr)
		if err != nil {
			if errors.Is(err, oaiproto.ErrResponseNotFound) {
				oaiproto.WriteError(w, http.StatusNotFound, fmt.Sprintf("response %q not found", req.PreviousResponseID))
				return
			}
			if errors.Is(err, oaiproto.ErrResponseUnauthorized) {
				oaiproto.WriteError(w, http.StatusForbidden, "response belongs to different principal or workspace")
				return
			}
			slog.Error("failed to retrieve previous response", "error", err)
			oaiproto.WriteError(w, http.StatusInternalServerError, "failed to retrieve previous response")
			return
		}

		// Build history from stored conversation items + output
		history = append(history, stored.ConversationItems...)
		history = append(history, outputToMessages(stored.Output)...)
	}

	// Translate input to messages and get conversation items
	// ToCompletionParams returns params with [system?] + current input, and conversationItems (current input only, no system)
	params, currentInputItems, err := req.ToCompletionParams()
	if err != nil {
		oaiproto.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Build full conversation items for storage: history + current input (NO system)
	conversationItems := append(history, currentInputItems...)

	// Build final messages for CompletionParams: [system?] + history + current input
	// params.Messages already has [system?] + current input
	// We need to insert history after system but before current input
	var finalMessages []providers.Message

	// Check if first message is system
	if len(params.Messages) > 0 && params.Messages[0].Role == providers.RoleSystem {
		finalMessages = append(finalMessages, params.Messages[0])     // System message
		finalMessages = append(finalMessages, history...)             // History
		finalMessages = append(finalMessages, params.Messages[1:]...) // Current input (without system)
	} else {
		finalMessages = append(finalMessages, history...)         // History
		finalMessages = append(finalMessages, params.Messages...) // Current input
	}

	// Update params with final message array
	params.Messages = finalMessages

	// Build gateway context (extracts X-Chargeback-Tags header)
	gatewayCtx, err := buildGatewayContext(r, principal, workspaceID, EndpointResponses)
	if err != nil {
		oaiproto.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Extract tool IDs from params (responses preserve tools from request)
	var toolIDs []string
	if len(params.Tools) > 0 {
		var extractErr error
		toolIDs, extractErr = tools.ExtractToolIDsFromParams(params.Tools)
		if extractErr != nil {
			oaiproto.WriteError(w, http.StatusBadRequest, extractErr.Error())
			return
		}
	}

	// Route to streaming or non-streaming
	if req.Stream {
		h.handleResponsesStreaming(w, ctx, principal, workspaceID, params, conversationItems, history, req.Model, gatewayCtx, toolIDs)
		return
	}

	// Non-streaming path
	result, err := h.runtime.Execute(ctx, principal, workspaceID, params, gatewayCtx, toolIDs)
	if err != nil {
		h.writeRuntimeError(w, r.Context(), err)
		return
	}

	// Set budget warning header
	if result.BudgetWarning != "" {
		w.Header().Set("X-Budget-Warning", result.BudgetWarning)
	}

	// Phase 8B: set gateway routing metadata headers
	oaiproto.SetGatewayHeaders(w, result.RouteOutcome, h.headersEnabled)

	// Translate to Response
	resp := oaiproto.FromChatCompletion(result.Response)
	resp.Model = req.Model // Use requested model, not resolved

	// Store response for chaining
	if h.responseStore != nil {
		wsIDStr := ""
		if workspaceID != nil {
			wsIDStr = workspaceID.String()
		}

		storedResp := &oaiproto.StoredResponse{
			ID:                resp.ID,
			PrincipalID:       principal.ID.String(),
			WorkspaceID:       wsIDStr,
			Model:             resp.Model,
			CreatedAt:         resp.Created,
			ConversationItems: conversationItems, // Already contains history + currentInput
			Output:            resp.Output,
			Usage:             resp.Usage,
		}
		if err := h.responseStore.Put(storedResp); err != nil {
			slog.Warn("failed to store response", "response_id", resp.ID, "error", err)
		}
	}

	// Return Response
	oaiproto.WriteJSON(w, http.StatusOK, resp)
}

// handleResponsesStreaming handles streaming responses with typed SSE events.
func (h *Handler) handleResponsesStreaming(w http.ResponseWriter, ctx context.Context, principal core.Principal, workspaceID *uuid.UUID, params providers.CompletionParams, conversationItems []providers.Message, history []providers.Message, requestedModel string, gatewayCtx core.GatewayContext, toolIDs []string) {
	// Phase 8B: Pre-flight Flusher check before ExecuteStream
	if _, ok := w.(http.Flusher); !ok {
		oaiproto.WriteError(w, http.StatusInternalServerError, "streaming not supported by this server")
		return
	}

	// Cap streaming wall-clock so a stalled upstream cannot hold the stream open
	// indefinitely (TM-015).
	ctx, cancel := context.WithTimeout(ctx, maxStreamDuration)
	defer cancel()

	// Execute stream via runtime
	result, err := h.runtime.ExecuteStream(ctx, principal, workspaceID, params, gatewayCtx, toolIDs)
	if err != nil {
		h.writeRuntimeError(w, ctx, err)
		return
	}

	// Set budget warning header BEFORE first SSE event
	if result.BudgetWarning != "" {
		w.Header().Set("X-Budget-Warning", result.BudgetWarning)
	}

	// Phase 8B: set gateway routing metadata headers
	oaiproto.SetGatewayHeaders(w, result.RouteOutcome, h.headersEnabled)

	// Create SSE writer
	sseWriter, err := oaiproto.NewSSEWriter(w)
	if err != nil {
		oaiproto.WriteError(w, http.StatusInternalServerError, "streaming not supported by this server")
		return
	}

	// Generate response ID
	responseID := "resp_" + uuid.New().String()

	// Emit response.created
	createdResp := &oaiproto.Response{
		ID:      responseID,
		Object:  "response",
		Status:  "in_progress",
		Model:   requestedModel,
		Output:  []oaiproto.OutputItem{},
		Created: time.Now().Unix(),
	}
	if err := sseWriter.WriteTypedEvent("response.created", map[string]any{"response": createdResp}); err != nil {
		slog.Warn("failed to write response.created", "error", err)
		return
	}

	// Track accumulated state
	var accumulatedText string
	var toolCalls []*providers.ToolCall   // Assemble tool calls in order
	toolCallIndex := make(map[string]int) // Map tool call ID to index for O(1) lookup
	var accumulatedUsage *providers.Usage
	messageItemEmitted := false
	messageItemID := "msg_" + uuid.New().String() // Generate once, reuse for added/done

	// Process chunks
	for chunk := range result.Chunks {
		if chunk.Usage != nil {
			// Accumulate usage (may be incremental or last-chunk-only)
			if accumulatedUsage == nil {
				accumulatedUsage = &providers.Usage{}
			}
			accumulatedUsage.PromptTokens += chunk.Usage.PromptTokens
			accumulatedUsage.CompletionTokens += chunk.Usage.CompletionTokens
			accumulatedUsage.TotalTokens += chunk.Usage.TotalTokens
		}

		if len(chunk.Choices) == 0 {
			continue
		}

		delta := chunk.Choices[0].Delta

		// Handle text content
		if delta.Content != "" {
			// Emit item.added and part.added on first content
			if !messageItemEmitted {
				itemAdded := map[string]any{
					"item": map[string]any{
						"type":  "message",
						"id":    messageItemID,
						"index": 0,
						"role":  "assistant",
					},
				}
				if err := sseWriter.WriteTypedEvent("response.output_item.added", itemAdded); err != nil {
					slog.Warn("failed to write output_item.added", "error", err)
					return
				}

				partAdded := map[string]any{
					"part": map[string]any{
						"type": "output_text",
					},
				}
				if err := sseWriter.WriteTypedEvent("response.content_part.added", partAdded); err != nil {
					slog.Warn("failed to write content_part.added", "error", err)
					return
				}

				messageItemEmitted = true
			}

			// Emit text delta
			deltaEvent := map[string]any{"delta": delta.Content}
			if err := sseWriter.WriteTypedEvent("response.output_text.delta", deltaEvent); err != nil {
				slog.Warn("failed to write output_text.delta", "error", err)
				return
			}

			accumulatedText += delta.Content
		}

		// Accumulate tool calls (may be streamed across multiple chunks)
		// Tool call arguments can stream across chunks — merge by ID
		for _, tc := range delta.ToolCalls {
			if idx, ok := toolCallIndex[tc.ID]; ok {
				// Merge arguments into existing tool call
				existing := toolCalls[idx]
				existing.Function.Arguments += tc.Function.Arguments
				if tc.Function.Name != "" {
					existing.Function.Name = tc.Function.Name
				}
				if tc.Type != "" {
					existing.Type = tc.Type
				}
			} else {
				// New tool call — append to slice and record index
				newToolCall := &providers.ToolCall{
					ID:   tc.ID,
					Type: tc.Type,
					Function: providers.FunctionCall{
						Name:      tc.Function.Name,
						Arguments: tc.Function.Arguments,
					},
				}
				toolCallIndex[tc.ID] = len(toolCalls)
				toolCalls = append(toolCalls, newToolCall)
			}
		}
	}

	// Check for stream errors BEFORE emitting done/completed events
	for err := range result.Errors {
		if err != nil {
			// Emit response.failed
			failedResp := &oaiproto.Response{
				ID:      responseID,
				Object:  "response",
				Status:  "failed",
				Model:   requestedModel,
				Output:  []oaiproto.OutputItem{},
				Created: createdResp.Created,
			}

			// Include accumulated output so far
			if accumulatedText != "" {
				failedResp.Output = append(failedResp.Output, oaiproto.OutputItem{
					Type:   "message",
					ID:     "msg_partial",
					Index:  0,
					Role:   "assistant",
					Status: "incomplete",
					Content: []oaiproto.OutputContent{
						{Type: "output_text", Text: accumulatedText},
					},
				})
			}

			slog.Error("runtime stream error", "error", err)
			failedEvent := map[string]any{
				"response": failedResp,
				"error":    "internal error",
			}
			if writeErr := sseWriter.WriteTypedEvent("response.failed", failedEvent); writeErr != nil {
				slog.Warn("failed to write response.failed", "error", writeErr)
			}

			// Do NOT store failed responses, do NOT emit done/completed
			return
		}
	}

	// Success path: emit done events
	var outputItems []oaiproto.OutputItem

	// Emit text done events if we had text
	if accumulatedText != "" {
		textDone := map[string]any{"text": accumulatedText}
		if err := sseWriter.WriteTypedEvent("response.output_text.done", textDone); err != nil {
			slog.Warn("failed to write output_text.done", "error", err)
			return
		}

		partDone := map[string]any{
			"part": map[string]any{
				"type": "output_text",
				"text": accumulatedText,
			},
		}
		if err := sseWriter.WriteTypedEvent("response.content_part.done", partDone); err != nil {
			slog.Warn("failed to write content_part.done", "error", err)
			return
		}

		messageItem := oaiproto.OutputItem{
			Type:   "message",
			ID:     messageItemID, // Reuse ID from item.added event
			Index:  0,
			Role:   "assistant",
			Status: "completed",
			Content: []oaiproto.OutputContent{
				{Type: "output_text", Text: accumulatedText},
			},
		}
		outputItems = append(outputItems, messageItem)

		itemDone := map[string]any{"item": messageItem}
		if err := sseWriter.WriteTypedEvent("response.output_item.done", itemDone); err != nil {
			slog.Warn("failed to write output_item.done", "error", err)
			return
		}
	}

	// Emit function_call items for each assembled tool call (in order)
	for _, tc := range toolCalls {
		fcItem := oaiproto.OutputItem{
			Type:      "function_call",
			ID:        "fc_" + uuid.New().String(),
			Index:     len(outputItems),
			CallID:    tc.ID,
			Name:      tc.Function.Name,
			Arguments: tc.Function.Arguments,
			Status:    "completed",
		}
		outputItems = append(outputItems, fcItem)

		itemAdded := map[string]any{"item": fcItem}
		if err := sseWriter.WriteTypedEvent("response.output_item.added", itemAdded); err != nil {
			slog.Warn("failed to write function_call item.added", "error", err)
			return
		}

		itemDone := map[string]any{"item": fcItem}
		if err := sseWriter.WriteTypedEvent("response.output_item.done", itemDone); err != nil {
			slog.Warn("failed to write function_call item.done", "error", err)
			return
		}
	}

	// Build completed response
	completedResp := &oaiproto.Response{
		ID:      responseID,
		Object:  "response",
		Status:  "completed",
		Model:   requestedModel,
		Output:  outputItems,
		Created: createdResp.Created,
	}

	// Add usage if available
	if accumulatedUsage != nil {
		completedResp.Usage = &oaiproto.ResponseUsage{
			InputTokens:  accumulatedUsage.PromptTokens,
			OutputTokens: accumulatedUsage.CompletionTokens,
			TotalTokens:  accumulatedUsage.TotalTokens,
		}
	}

	// Emit response.completed
	completedEvent := map[string]any{"response": completedResp}
	if err := sseWriter.WriteTypedEvent("response.completed", completedEvent); err != nil {
		slog.Warn("failed to write response.completed", "error", err)
		return
	}

	// Store response for chaining (only on success)
	if h.responseStore != nil {
		wsIDStr := ""
		if workspaceID != nil {
			wsIDStr = workspaceID.String()
		}

		storedResp := &oaiproto.StoredResponse{
			ID:                completedResp.ID,
			PrincipalID:       principal.ID.String(),
			WorkspaceID:       wsIDStr,
			Model:             completedResp.Model,
			CreatedAt:         completedResp.Created,
			ConversationItems: conversationItems, // history + current input, no system
			Output:            completedResp.Output,
			Usage:             completedResp.Usage,
		}
		if err := h.responseStore.Put(storedResp); err != nil {
			slog.Warn("failed to store response", "response_id", completedResp.ID, "error", err)
		}
	}
}

// outputToMessages converts Response output items to providers.Message for chaining.
func outputToMessages(output []oaiproto.OutputItem) []providers.Message {
	var messages []providers.Message

	for _, item := range output {
		switch item.Type {
		case "message":
			// Extract and concatenate all text from content parts
			var textParts []string
			for _, c := range item.Content {
				if c.Type == "output_text" && c.Text != "" {
					textParts = append(textParts, c.Text)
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
			messages = append(messages, providers.Message{
				Role:    providers.RoleAssistant,
				Content: textContent,
			})
		case "function_call":
			// Convert to tool call message
			messages = append(messages, providers.Message{
				Role: providers.RoleAssistant,
				ToolCalls: []providers.ToolCall{
					{
						ID:   item.CallID,
						Type: "function",
						Function: providers.FunctionCall{
							Name:      item.Name,
							Arguments: item.Arguments,
						},
					},
				},
			})
		}
	}

	return messages
}
