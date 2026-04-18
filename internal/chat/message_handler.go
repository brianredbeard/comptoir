package chat

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/platform/llm"
	providerPkg "github.com/redhat/chatplatform/internal/platform/provider"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// MessageHandler handles message endpoints
type MessageHandler struct {
	msgStore    *MessageStore
	convStore   *Store
	registry    *llm.ProviderRegistry
	checker     rebac.Checker
	ragClient   *providerPkg.RAGClient
	limitGetter LimitGetter
}

// NewMessageHandler creates a new message handler
func NewMessageHandler(msgStore *MessageStore, convStore *Store, registry *llm.ProviderRegistry, checker rebac.Checker, ragClient *providerPkg.RAGClient, limitGetter LimitGetter) *MessageHandler {
	return &MessageHandler{
		msgStore:    msgStore,
		convStore:   convStore,
		registry:    registry,
		checker:     checker,
		ragClient:   ragClient,
		limitGetter: limitGetter,
	}
}

// SendMessageRequest is the request body for sending a message
type SendMessageRequest struct {
	Content string `json:"content"`
}

// HandleSendMessage handles POST /conversations/{id}/messages
// If Accept: text/event-stream, streams the response via SSE
func (h *MessageHandler) HandleSendMessage(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
		return
	}

	// ReBAC check — need edit permission to send messages
	if h.checker != nil {
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "conversation",
			ResourceID:   convID.String(),
			Permission:   "edit",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
			return
		}
	}

	conv, err := h.convStore.GetByID(r.Context(), convID)
	if err != nil || conv == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
	}

	var req SendMessageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	if req.Content == "" {
		api.WriteError(w, http.StatusBadRequest, "EMPTY_MESSAGE", "message content is required")
		return
	}

	// Check registry availability before saving if streaming is requested
	isStreaming := r.Header.Get("Accept") == "text/event-stream"
	if isStreaming && h.registry == nil {
		api.WriteError(w, http.StatusServiceUnavailable, "PROVIDER_UNAVAILABLE", "provider registry not available")
		return
	}

	// Save user message
	userMsg := &models.Message{
		ConversationID: convID,
		Role:           "user",
		Content:        req.Content,
	}
	if err := h.msgStore.Create(r.Context(), userMsg); err != nil {
		slog.Error("save user message failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to save message")
		return
	}

	// Non-streaming: return the saved message
	if !isStreaming {
		api.WriteJSON(w, http.StatusCreated, userMsg)
		return
	}

	// Streaming response via SSE (registry availability already checked above)

	// Build chat history
	history, err := h.msgStore.ListByConversation(r.Context(), convID, nil, 100)
	if err != nil {
		slog.Error("load chat history failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to load chat history")
		return
	}

	// Check context window limit before calling provider
	if h.limitGetter != nil {
		if err := CheckContextLimit(r.Context(), h.limitGetter, conv.ModelID, history); err != nil {
			var limitErr *ContextLimitError
			if errors.As(err, &limitErr) {
				api.WriteError(w, http.StatusBadRequest, "CONTEXT_LIMIT_EXCEEDED", limitErr.Error())
				return
			}
		}
	}

	// Build any-llm-go messages from history
	llmMessages := make([]providers.Message, 0, len(history)+2)

	// Add system prompt as first message if present
	if conv.SystemPrompt != "" {
		llmMessages = append(llmMessages, providers.Message{
			Role:    providers.RoleSystem,
			Content: conv.SystemPrompt,
		})
	}

	// Inject RAG context if workspace has documents
	if conv.WorkspaceID != nil && h.ragClient != nil {
		ragMsgs, err := BuildRAGContext(r.Context(), h.ragClient, req.Content, conv.WorkspaceID.String())
		if err != nil {
			slog.Warn("RAG context retrieval failed", "error", err)
		} else if len(ragMsgs) > 0 {
			llmMessages = append(llmMessages, ragMsgs...)
		}
	}

	for _, msg := range history {
		llmMessages = append(llmMessages, providers.Message{
			Role:    msg.Role,
			Content: msg.Content,
		})
	}

	// Get provider for this model
	provider, modelID, err := h.registry.GetProviderForModel(r.Context(), conv.ModelID)
	if err != nil {
		slog.Error("get provider failed", "error", err, "model", conv.ModelID)
		api.WriteError(w, http.StatusServiceUnavailable, "PROVIDER_UNAVAILABLE", "provider not available")
		return
	}

	// Build streaming request
	params := providers.CompletionParams{
		Model:    modelID,
		Messages: llmMessages,
	}

	// Start streaming
	chunks, errs := provider.CompletionStream(r.Context(), params)

	// Commit to SSE response
	sse, err := NewSSEWriter(w)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "STREAM_ERROR", "streaming not supported")
		return
	}

	var fullContent string
	var finalModel string
	var promptTokens, completionTokens, totalTokens int

	// Consume chunks from any-llm-go provider
	for chunk := range chunks {
		if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
			content := chunk.Choices[0].Delta.Content
			fullContent += content
			if err := sse.WriteToken(content); err != nil {
				slog.Error("write SSE token failed", "error", err)
				return
			}
		}

		if chunk.Model != "" {
			finalModel = chunk.Model
		}
		if chunk.Usage != nil {
			promptTokens = chunk.Usage.PromptTokens
			completionTokens = chunk.Usage.CompletionTokens
			totalTokens = chunk.Usage.TotalTokens
		}
	}

	// Check for stream errors
	if err := <-errs; err != nil {
		slog.Error("stream error", "error", err)
		sse.WriteError("STREAM_ERROR", err.Error())
		return
	}

	// Send done event
	if err := sse.WriteDone(DoneEvent{
		Model:            finalModel,
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
		TotalTokens:      totalTokens,
	}); err != nil {
		slog.Error("write SSE done failed", "error", err)
		return
	}

	// Save assistant message
	assistantMsg := &models.Message{
		ConversationID: convID,
		Role:           "assistant",
		Content:        fullContent,
		ModelID:        finalModel,
		TokenCount:     &totalTokens,
	}
	if err := h.msgStore.Create(r.Context(), assistantMsg); err != nil {
		slog.Error("save assistant message failed", "error", err)
	}
}

// HandleListMessages handles GET /conversations/{id}/messages
func (h *MessageHandler) HandleListMessages(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
		return
	}

	// ReBAC check — need view permission to list messages
	if h.checker != nil {
		allowed, checkErr := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "conversation",
			ResourceID:   convID.String(),
			Permission:   "view",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if checkErr != nil || !allowed {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
			return
		}
	}

	conv, getErr := h.convStore.GetByID(r.Context(), convID)
	if getErr != nil || conv == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
	}

	msgs, err := h.msgStore.ListByConversation(r.Context(), convID, nil, 200)
	if err != nil {
		slog.Error("list messages failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list messages")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"messages": msgs})
}

// HandleInsertMessage saves a message without triggering AI response
func (h *MessageHandler) HandleInsertMessage(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
		return
	}

	var req struct {
		Content string `json:"content"`
		Role    string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Validate role
	if req.Role != "user" && req.Role != "assistant" && req.Role != "system" {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ROLE", "role must be user, assistant, or system")
		return
	}

	// ReBAC check — need edit permission
	if h.checker != nil {
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "conversation",
			ResourceID:   convID.String(),
			Permission:   "edit",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "edit permission required")
			return
		}
	}

	// Save message
	msg := &models.Message{
		ConversationID: convID,
		Role:           req.Role,
		Content:        req.Content,
	}
	if err := h.msgStore.Create(r.Context(), msg); err != nil {
		slog.Error("insert message failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to insert message")
		return
	}

	audit.LogEvent(r.Context(), user.ID.String(), "user", "message.insert", "message", msg.ID.String())
	api.WriteJSON(w, http.StatusCreated, msg)
}

// HandleDeleteMessage soft-deletes a message
func (h *MessageHandler) HandleDeleteMessage(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
		return
	}

	msgID, err := uuid.Parse(chi.URLParam(r, "messageId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_MESSAGE_ID", "invalid message ID")
		return
	}

	// Verify message belongs to this conversation
	belongs, err := h.msgStore.BelongsToConversation(r.Context(), msgID, convID)
	if err != nil || !belongs {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "message not found")
		return
	}

	// ReBAC check — need edit permission
	if h.checker != nil {
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "conversation",
			ResourceID:   convID.String(),
			Permission:   "edit",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "edit permission required")
			return
		}
	}

	if err := h.msgStore.SoftDelete(r.Context(), msgID); err != nil {
		slog.Error("soft delete message failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete message")
		return
	}

	audit.LogEvent(r.Context(), user.ID.String(), "user", "message.delete", "message", msgID.String())
	w.WriteHeader(http.StatusNoContent)
}

// HandleGetUsage returns conversation token usage
func (h *MessageHandler) HandleGetUsage(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
		return
	}

	// ReBAC check — need view permission
	if h.checker != nil {
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "conversation",
			ResourceID:   convID.String(),
			Permission:   "view",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "view permission required")
			return
		}
	}

	// Get conversation to determine model
	conv, err := h.convStore.GetByID(r.Context(), convID)
	if err != nil || conv == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
	}

	// Get token usage from message store
	usedTokens, err := h.msgStore.GetConversationUsage(r.Context(), convID)
	if err != nil {
		slog.Error("get usage failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to get usage")
		return
	}

	// Get model limit
	var limit int
	if h.limitGetter != nil {
		limit, _ = h.limitGetter.GetModelLimit(r.Context(), parseProviderName(conv.ModelID), parseModelID(conv.ModelID))
	}
	if limit == 0 {
		limit = 32768 // default fallback
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"used_tokens": usedTokens,
		"limit":       limit,
		"model":       conv.ModelID,
	})
}

func parseProviderName(modelID string) string {
	for i := 0; i < len(modelID); i++ {
		if modelID[i] == '/' {
			return modelID[:i]
		}
	}
	return ""
}

func parseModelID(fullID string) string {
	for i := 0; i < len(fullID); i++ {
		if fullID[i] == '/' {
			return fullID[i+1:]
		}
	}
	return fullID
}

// RegisterMessageRoutes mounts message routes on the given router
func (h *MessageHandler) RegisterMessageRoutes(r chi.Router) {
	r.Post("/conversations/{id}/messages", h.HandleSendMessage)
	r.Post("/conversations/{id}/messages/insert", h.HandleInsertMessage)
	r.Get("/conversations/{id}/messages", h.HandleListMessages)
	r.Delete("/conversations/{id}/messages/{messageId}", h.HandleDeleteMessage)
	r.Get("/conversations/{id}/usage", h.HandleGetUsage)
}
