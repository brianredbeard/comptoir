package mcp

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/mcpctrl"
	"github.com/redhat/chatplatform/internal/rebac"
)

// SSEWriter interface for writing Server-Sent Events
type SSEWriter interface {
	WriteToken(content string) error
	WriteDone(event interface{}) error
	WriteError(code, message string) error
	WriteWarning(message string) error
	WriteToolCall(data interface{}) error
	WriteToolResult(data interface{}) error
}

// ToolLoopSession represents an MCP session for tool execution
type ToolLoopSession interface {
	CallTool(ctx context.Context, name string, args map[string]interface{}) (string, error)
	Close() error
}

// ToolLoopSessionFactory creates MCP sessions
type ToolLoopSessionFactory interface {
	CreateSession(ctx context.Context, serverDef interface{}, userAccessToken string) (ToolLoopSession, error)
}

// AuditLogger logs audit events
type AuditLogger interface {
	Log(ctx context.Context, event *AuditEvent)
}

// AuditEvent represents an audit log entry (simplified)
type AuditEvent struct {
	Timestamp    time.Time
	ActorID      string
	ActorType    string
	Action       string
	ResourceType string
	ResourceID   string
	Detail       interface{}
}

// StreamWithToolLoopParams holds parameters for the tool loop
type StreamWithToolLoopParams struct {
	Provider        providers.Provider
	Params          providers.CompletionParams
	SSE             SSEWriter
	SessionFactory  ToolLoopSessionFactory
	ToolRouting     map[string]mcpctrl.ToolRouting
	ServerDefs      map[uuid.UUID]interface{} // map[serverID]→ServerDef
	UserAccessToken string
	MaxIterations   int
	MaxToolTokens   int
	Checker         rebac.Checker
	UserID          uuid.UUID
	AuditLog        AuditLogger
	// Optional overrides for automated execution (workspace-scoped auth)
	SubjectType string // if set, use instead of deriving from PrincipalContext
	SubjectID   string // if set, use instead of deriving from PrincipalContext
}

// StreamWithToolLoop executes the tool-call loop during chat streaming
func StreamWithToolLoop(ctx context.Context, params StreamWithToolLoopParams) (string, string, *providers.Usage, error) {
	var fullContent string
	var finalModel string
	var usage *providers.Usage

	iteration := 0
	messages := params.Params.Messages
	cumulativeTokens := 0

	for iteration < params.MaxIterations {
		iteration++

		// Warn if approaching max iterations
		if iteration == params.MaxIterations-2 && params.SSE != nil {
			params.SSE.WriteWarning("Approaching maximum tool call iterations")
		}

		// Update params with current messages
		params.Params.Messages = messages

		chunks, errs := params.Provider.CompletionStream(ctx, params.Params)

		var iterContent string
		var finishReason string

		// Buffer for assembling fragmented tool calls
		// Key: tool call ID, Value: accumulated ToolCall
		//
		// Protocol note: This implementation handles fragmented streaming where:
		// - First chunk contains ID + optional partial name/arguments
		// - Subsequent chunks may omit ID and continue the last tool call
		// - Multiple tool calls can be interleaved with explicit IDs
		//
		// Known limitation: ID-less continuation chunks in ambiguous multi-call streams
		// are assigned to lastToolCallID. This works for single-call fragmentation
		// (common in OpenAI-style streaming) but could misassemble if a provider sends:
		// 1. Tool A with ID "call_1"
		// 2. Tool B with ID "call_2"
		// 3. Continuation chunk with no ID (intended for call_1, assigned to call_2)
		//
		// No known provider exhibits this pattern. If needed, key by provider-specific
		// index field in addition to ID.
		toolCallBuffer := make(map[string]*providers.ToolCall)
		var toolCallOrder []string // Preserve order of first appearance
		var lastToolCallID string  // Track most recent tool call for ID-less continuations

		// Consume chunks and assemble tool calls
		for chunk := range chunks {
			if len(chunk.Choices) > 0 {
				choice := chunk.Choices[0]
				delta := choice.Delta

				if delta.Content != "" {
					iterContent += delta.Content
					if params.SSE != nil {
						params.SSE.WriteToken(delta.Content)
					}
				}

				// Assemble tool calls from deltas by merging fragments
				if len(delta.ToolCalls) > 0 {
					for _, tc := range delta.ToolCalls {
						// Determine effective ID: use tc.ID if present, else continue last tool call
						effectiveID := tc.ID
						if effectiveID == "" {
							// Continuation chunk without ID — assume it continues the last tool call
							if lastToolCallID == "" {
								// No prior tool call to continue, skip this delta
								continue
							}
							effectiveID = lastToolCallID
						} else {
							// New or explicit tool call ID — update last seen ID
							lastToolCallID = effectiveID
						}

						existing, found := toolCallBuffer[effectiveID]
						if !found {
							// First fragment for this tool call - initialize
							toolCallBuffer[effectiveID] = &providers.ToolCall{
								ID:   effectiveID,
								Type: tc.Type,
								Function: providers.FunctionCall{
									Name:      tc.Function.Name,
									Arguments: tc.Function.Arguments,
								},
							}
							toolCallOrder = append(toolCallOrder, effectiveID)
						} else {
							// Subsequent fragment - merge name and concatenate arguments
							if tc.Function.Name != "" {
								existing.Function.Name += tc.Function.Name
							}
							if tc.Function.Arguments != "" {
								existing.Function.Arguments += tc.Function.Arguments
							}
							// Update Type if provided in continuation (some providers repeat it)
							if tc.Type != "" {
								existing.Type = tc.Type
							}
						}
					}
				}

				if choice.FinishReason != "" {
					finishReason = choice.FinishReason
				}
			}

			if chunk.Model != "" {
				finalModel = chunk.Model
			}
			if chunk.Usage != nil {
				usage = chunk.Usage
			}
		}

		// Assemble final tool calls in order
		var toolCalls []providers.ToolCall
		for _, id := range toolCallOrder {
			toolCalls = append(toolCalls, *toolCallBuffer[id])
		}

		// Check for stream errors
		if err := <-errs; err != nil {
			return "", "", nil, err
		}

		// If no tool calls, we're done
		if finishReason != providers.FinishReasonToolCalls || len(toolCalls) == 0 {
			fullContent += iterContent
			break
		}

		// Execute tool calls
		var toolResults []providers.Message

		for _, tc := range toolCalls {
			// Notify via SSE
			if params.SSE != nil {
				params.SSE.WriteToolCall(map[string]interface{}{
					"id":        tc.ID,
					"name":      tc.Function.Name,
					"arguments": tc.Function.Arguments,
				})
			}

			// Look up routing
			routing, ok := params.ToolRouting[tc.Function.Name]
			if !ok {
				// Tool not found - send error result to LLM
				toolResults = append(toolResults, providers.Message{
					Role:       "tool",
					ToolCallID: tc.ID,
					Content:    "Error: tool not found",
				})
				continue
			}

			// ReBAC check - derive subject from PrincipalContext or use overrides
			if params.Checker != nil {
				var subjectType, subjectID string

				// Use overrides if set (for automated/workspace-scoped execution)
				if params.SubjectType != "" {
					subjectType = params.SubjectType
					subjectID = params.SubjectID
				} else {
					// Derive from principal context (interactive/user execution)
					principal := auth.PrincipalFromContext(ctx)
					subjectType = "user"
					subjectID = params.UserID.String()

					if principal != nil {
						switch principal.PrincipalType {
						case auth.PrincipalUser:
							subjectType = "user"
							if principal.UserID != nil {
								subjectID = principal.UserID.String()
							}
						case auth.PrincipalServiceAccount:
							subjectType = "service_account"
							if principal.ServiceAccountID != nil {
								subjectID = principal.ServiceAccountID.String()
							}
						}
					}
				}

				allowed, err := params.Checker.Check(ctx, rebac.CheckRequest{
					ResourceType: "mcp_server",
					ResourceID:   routing.ServerID.String(),
					Permission:   "invoke",
					SubjectType:  subjectType,
					SubjectID:    subjectID,
				})
				if err != nil || !allowed {
					// Audit log for permission denied attempt
					if params.AuditLog != nil {
						denialReason := "permission check failed"
						if err != nil {
							denialReason = err.Error()
						}

						detail := map[string]interface{}{
							"server_id":         routing.ServerID.String(),
							"server_name":       routing.ServerName,
							"tool_name":         tc.Function.Name,
							"arguments":         tc.Function.Arguments,
							"success":           false,
							"permission_denied": true,
							"denial_reason":     denialReason,
						}

						params.AuditLog.Log(ctx, &AuditEvent{
							Timestamp:    time.Now(),
							ActorID:      subjectID,
							ActorType:    subjectType,
							Action:       "mcp.tool_call",
							ResourceType: "mcp_server",
							ResourceID:   routing.ServerID.String(),
							Detail:       detail,
						})
					}

					toolResults = append(toolResults, providers.Message{
						Role:       "tool",
						ToolCallID: tc.ID,
						Content:    "Error: permission denied",
					})
					if params.SSE != nil {
						params.SSE.WriteToolResult(map[string]interface{}{
							"tool_call_id": tc.ID,
							"name":         tc.Function.Name,
							"content":      "Error: permission denied",
						})
					}
					continue
				}
			}

			// Get server def
			serverDef := params.ServerDefs[routing.ServerID]
			if serverDef == nil {
				toolResults = append(toolResults, providers.Message{
					Role:       "tool",
					ToolCallID: tc.ID,
					Content:    "Error: server not found",
				})
				continue
			}

			// Create per-user MCP session
			session, err := params.SessionFactory.CreateSession(ctx, serverDef, params.UserAccessToken)
			if err != nil {
				toolResults = append(toolResults, providers.Message{
					Role:       "tool",
					ToolCallID: tc.ID,
					Content:    "Error: failed to connect to MCP server",
				})
				if params.SSE != nil {
					params.SSE.WriteToolResult(map[string]interface{}{
						"tool_call_id": tc.ID,
						"name":         tc.Function.Name,
						"content":      "Error: " + err.Error(),
					})
				}
				continue
			}

			// Parse arguments
			var args map[string]interface{}
			if tc.Function.Arguments != "" {
				json.Unmarshal([]byte(tc.Function.Arguments), &args)
			}

			// Call tool — use tc.Function.Name (the LLM's function call name)
			// since routing.ToolName is not populated by GetToolsForConversation
			toolName := tc.Function.Name
			startTime := time.Now()
			result, err := session.CallTool(ctx, toolName, args)
			duration := time.Since(startTime)
			session.Close()

			// Audit log
			if params.AuditLog != nil {
				var actorType, actorID string

				// Use subject overrides if set (for workspace-scoped execution)
				if params.SubjectType != "" {
					actorType = params.SubjectType
					actorID = params.SubjectID
				} else {
					// Derive from principal context (interactive execution)
					principal := auth.PrincipalFromContext(ctx)
					actorType = "user"
					actorID = params.UserID.String()
					if principal != nil {
						actorType = string(principal.PrincipalType)
						actorID = principal.PrincipalID
					}
				}

				detail := map[string]interface{}{
					"server_id":   routing.ServerID.String(),
					"server_name": routing.ServerName,
					"tool_name":   tc.Function.Name,
					"arguments":   tc.Function.Arguments,
					"duration_ms": duration.Milliseconds(),
					"success":     err == nil,
				}
				if err != nil {
					detail["error"] = err.Error()
				} else {
					// Truncate result to first 200 chars for audit log
					if len(result) > 200 {
						detail["result_preview"] = result[:200] + "..."
					} else {
						detail["result_preview"] = result
					}
				}

				params.AuditLog.Log(ctx, &AuditEvent{
					Timestamp:    time.Now(),
					ActorID:      actorID,
					ActorType:    actorType,
					Action:       "mcp.tool_call",
					ResourceType: "mcp_server",
					ResourceID:   routing.ServerID.String(),
					Detail:       detail,
				})
			}

			if err != nil {
				toolResults = append(toolResults, providers.Message{
					Role:       "tool",
					ToolCallID: tc.ID,
					Content:    "Error: " + err.Error(),
				})
			} else {
				toolResults = append(toolResults, providers.Message{
					Role:       "tool",
					ToolCallID: tc.ID,
					Content:    result,
				})
			}

			// Notify via SSE
			if params.SSE != nil {
				params.SSE.WriteToolResult(map[string]interface{}{
					"tool_call_id": tc.ID,
					"name":         tc.Function.Name,
					"content":      result,
				})
			}
		}

		// Append assistant message with tool calls and tool results to history
		messages = append(messages, providers.Message{
			Role:      "assistant",
			ToolCalls: toolCalls,
		})
		messages = append(messages, toolResults...)

		// Token counting guard - estimate cumulative tokens
		for _, result := range toolResults {
			if content, ok := result.Content.(string); ok {
				cumulativeTokens += len(content) / 4 // Rough estimate: 4 chars per token
			}
		}

		// Exit early if we're approaching context window limit
		if cumulativeTokens > params.MaxToolTokens {
			if params.SSE != nil {
				params.SSE.WriteWarning("Tool results approaching context window limit - stopping tool loop")
			}
			break
		}

		// Loop continues - next iteration will re-call LLM with tool results
	}

	return fullContent, finalModel, usage, nil
}
