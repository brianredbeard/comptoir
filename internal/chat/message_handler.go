package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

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

// UsageRecorder records token usage for cost tracking
type UsageRecorder interface {
	Record(ctx context.Context, userID uuid.UUID, workspaceID *uuid.UUID, providerName, modelID string, conversationID, messageID uuid.UUID, inputTokens, outputTokens int, costCenter string) error
	GetUserBudget(ctx context.Context, userID uuid.UUID) (budget *float64, resetDay int, currentSpend float64, err error)
}

// MessageStoreInterface defines message store methods
type MessageStoreInterface interface {
	Create(ctx context.Context, msg *models.Message) error
	ListByConversation(ctx context.Context, conversationID uuid.UUID, cursor *uuid.UUID, limit int) ([]*models.Message, error)
	BelongsToConversation(ctx context.Context, messageID, conversationID uuid.UUID) (bool, error)
	SoftDelete(ctx context.Context, id uuid.UUID) error
	GetConversationUsage(ctx context.Context, conversationID uuid.UUID) (int, error)
}

// AttachmentStoreInterface defines attachment store methods
type AttachmentStoreInterface interface {
	GetByID(ctx context.Context, id uuid.UUID) (*models.Attachment, error)
	ListByMessage(ctx context.Context, messageID uuid.UUID) ([]*models.Attachment, error)
	LinkToMessage(ctx context.Context, attachmentIDs []uuid.UUID, messageID uuid.UUID) error
}

// MessageHandler handles message endpoints
type MessageHandler struct {
	msgStore    MessageStoreInterface
	convStore   ConversationStoreInterface
	registry    *llm.ProviderRegistry
	checker     rebac.Checker
	ragClient   *providerPkg.RAGClient
	limitGetter LimitGetter
	attStore    AttachmentStoreInterface
	usageStore  UsageRecorder
}

// NewMessageHandler creates a new message handler
func NewMessageHandler(msgStore MessageStoreInterface, convStore ConversationStoreInterface, registry *llm.ProviderRegistry, checker rebac.Checker, ragClient *providerPkg.RAGClient, limitGetter LimitGetter) *MessageHandler {
	return &MessageHandler{
		msgStore:    msgStore,
		convStore:   convStore,
		registry:    registry,
		checker:     checker,
		ragClient:   ragClient,
		limitGetter: limitGetter,
	}
}

// WithAttachmentStore sets the attachment store for loading message attachments
func (h *MessageHandler) WithAttachmentStore(store AttachmentStoreInterface) *MessageHandler {
	h.attStore = store
	return h
}

// WithUsageStore sets the usage store for cost tracking
func (h *MessageHandler) WithUsageStore(store UsageRecorder) *MessageHandler {
	h.usageStore = store
	return h
}

// SendMessageRequest is the request body for sending a message
type SendMessageRequest struct {
	Content       string   `json:"content"`
	AttachmentIDs []string `json:"attachment_ids,omitempty"`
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

	// Validate attachment IDs if provided
	var attachmentIDs []uuid.UUID
	if len(req.AttachmentIDs) > 0 && h.attStore != nil {
		for _, idStr := range req.AttachmentIDs {
			attID, err := uuid.Parse(idStr)
			if err != nil {
				api.WriteError(w, http.StatusBadRequest, "INVALID_ATTACHMENT_ID", "invalid attachment ID format")
				return
			}
			// Verify attachment belongs to this conversation and is pending
			att, err := h.attStore.GetByID(r.Context(), attID)
			if err != nil || att == nil || att.ConversationID != convID || att.MessageID != nil {
				api.WriteError(w, http.StatusBadRequest, "INVALID_ATTACHMENT", "attachment not found or already linked")
				return
			}
			attachmentIDs = append(attachmentIDs, attID)
		}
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

	// Link attachments to this message
	if len(attachmentIDs) > 0 && h.attStore != nil {
		if err := h.attStore.LinkToMessage(r.Context(), attachmentIDs, userMsg.ID); err != nil {
			slog.Error("link attachments failed", "error", err)
			// Continue anyway — message is already saved
		}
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

	// Check budget before streaming
	budgetWarning := ""
	if h.usageStore != nil {
		if exceeded, warning := checkUserBudget(r.Context(), h.usageStore, user.ID); exceeded {
			api.WriteError(w, http.StatusPaymentRequired, "BUDGET_EXCEEDED", "Monthly budget exceeded")
			return
		} else if warning != "" {
			budgetWarning = warning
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

	// Inject RAG context from workspace documents
	if conv.WorkspaceID != nil && h.ragClient != nil {
		ragMsgs, err := BuildRAGContext(r.Context(), h.ragClient, req.Content, conv.WorkspaceID.String())
		if err != nil {
			slog.Warn("RAG context retrieval failed", "error", err)
		} else if len(ragMsgs) > 0 {
			llmMessages = append(llmMessages, ragMsgs...)
		}
	}

	// Inject RAG context from message attachments with mode=rag
	if len(attachmentIDs) > 0 && h.ragClient != nil && h.attStore != nil {
		chunks, err := RetrieveAttachmentChunks(r.Context(), h.ragClient, req.Content, attachmentIDs)
		if err != nil {
			slog.Warn("attachment RAG retrieval failed", "error", err)
		} else if len(chunks) > 0 {
			var contextParts []string
			for _, c := range chunks {
				contextParts = append(contextParts, fmt.Sprintf("[From %s] %s", c.Filename, c.Content))
			}
			llmMessages = append(llmMessages, providers.Message{
				Role:    providers.RoleSystem,
				Content: "Context from attached files:\n\n" + strings.Join(contextParts, "\n\n"),
			})
		}
	}

	for _, msg := range history {
		content := msg.Content

		// Augment content with attachment text for messages with full-mode attachments
		if h.attStore != nil && msg.Role == "user" {
			atts, err := h.attStore.ListByMessage(r.Context(), msg.ID)
			if err == nil && len(atts) > 0 {
				var attachmentContext []string
				for _, att := range atts {
					if att.Mode == "full" && att.ExtractedContent != nil && *att.ExtractedContent != "" {
						attachmentContext = append(attachmentContext, fmt.Sprintf("[Attachment: %s]\n%s", att.Filename, *att.ExtractedContent))
					}
				}
				if len(attachmentContext) > 0 {
					content = strings.Join(attachmentContext, "\n\n") + "\n\n" + content
				}
			}
		}

		llmMessages = append(llmMessages, providers.Message{
			Role:    msg.Role,
			Content: content,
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

	// Send budget warning if present
	if budgetWarning != "" {
		if err := sse.WriteWarning(budgetWarning); err != nil {
			slog.Error("write budget warning failed", "error", err)
		}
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

	// Record token usage for cost tracking
	if h.usageStore != nil && user != nil {
		// Log error if provider returned zero tokens - indicates cost tracking bypass
		if promptTokens == 0 && completionTokens == 0 {
			slog.Error("provider returned zero tokens - cost tracking bypassed", "provider_model", finalModel, "user", user.ID, "message", assistantMsg.ID)
		}
		recordUsage(r.Context(), h.usageStore, user.ID, conv, assistantMsg.ID, promptTokens, completionTokens, finalModel)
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

	// Load attachments for each message
	if h.attStore != nil {
		for _, msg := range msgs {
			atts, err := h.attStore.ListByMessage(r.Context(), msg.ID)
			if err != nil {
				slog.Warn("failed to load attachments for message", "message_id", msg.ID, "error", err)
				continue
			}
			msg.Attachments = atts
		}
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

// RegenerateRequest is the request body for message regeneration
type RegenerateRequest struct {
	ModelID string `json:"model_id,omitempty"`
}

// HandleRegenerateMessage handles POST /conversations/{id}/messages/regenerate
// Regenerates the last AI response, optionally with a different model
func (h *MessageHandler) HandleRegenerateMessage(w http.ResponseWriter, r *http.Request) {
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
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
			return
		}
	}

	conv, err := h.convStore.GetByID(r.Context(), convID)
	if err != nil || conv == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
	}

	var req RegenerateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Determine model to use: request model_id or conversation default
	targetModel := conv.ModelID
	if req.ModelID != "" {
		targetModel = req.ModelID
	}

	// Check registry availability
	if h.registry == nil {
		api.WriteError(w, http.StatusServiceUnavailable, "PROVIDER_UNAVAILABLE", "provider registry not available")
		return
	}

	// Build chat history (same as HandleSendMessage)
	history, err := h.msgStore.ListByConversation(r.Context(), convID, nil, 100)
	if err != nil {
		slog.Error("load chat history failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to load chat history")
		return
	}

	// Check context window limit
	if h.limitGetter != nil {
		if err := CheckContextLimit(r.Context(), h.limitGetter, targetModel, history); err != nil {
			var limitErr *ContextLimitError
			if errors.As(err, &limitErr) {
				api.WriteError(w, http.StatusBadRequest, "CONTEXT_LIMIT_EXCEEDED", limitErr.Error())
				return
			}
		}
	}

	// Check budget before streaming
	budgetWarningRegen := ""
	if h.usageStore != nil {
		if exceeded, warning := checkUserBudget(r.Context(), h.usageStore, user.ID); exceeded {
			api.WriteError(w, http.StatusPaymentRequired, "BUDGET_EXCEEDED", "Monthly budget exceeded")
			return
		} else if warning != "" {
			budgetWarningRegen = warning
		}
	}

	// Build llmMessages (reuse pattern from HandleSendMessage)
	llmMessages := make([]providers.Message, 0, len(history)+2)

	// Add system prompt
	if conv.SystemPrompt != "" {
		llmMessages = append(llmMessages, providers.Message{
			Role:    providers.RoleSystem,
			Content: conv.SystemPrompt,
		})
	}

	// Inject RAG context from workspace documents
	if conv.WorkspaceID != nil && h.ragClient != nil {
		// Get content from the last user message for RAG query
		var lastUserContent string
		for i := len(history) - 1; i >= 0; i-- {
			if history[i].Role == "user" {
				lastUserContent = history[i].Content
				break
			}
		}
		if lastUserContent != "" {
			ragMsgs, err := BuildRAGContext(r.Context(), h.ragClient, lastUserContent, conv.WorkspaceID.String())
			if err != nil {
				slog.Warn("RAG context retrieval failed", "error", err)
			} else if len(ragMsgs) > 0 {
				llmMessages = append(llmMessages, ragMsgs...)
			}
		}
	}

	// Add message history
	for _, msg := range history {
		content := msg.Content

		// Augment with full-mode attachment content
		if h.attStore != nil && msg.Role == "user" {
			atts, err := h.attStore.ListByMessage(r.Context(), msg.ID)
			if err == nil && len(atts) > 0 {
				var attachmentContext []string
				for _, att := range atts {
					if att.Mode == "full" && att.ExtractedContent != nil && *att.ExtractedContent != "" {
						attachmentContext = append(attachmentContext, fmt.Sprintf("[Attachment: %s]\n%s", att.Filename, *att.ExtractedContent))
					}
				}
				if len(attachmentContext) > 0 {
					content = strings.Join(attachmentContext, "\n\n") + "\n\n" + content
				}
			}
		}

		llmMessages = append(llmMessages, providers.Message{
			Role:    msg.Role,
			Content: content,
		})
	}

	// Get provider for target model
	provider, modelID, err := h.registry.GetProviderForModel(r.Context(), targetModel)
	if err != nil {
		slog.Error("get provider failed", "error", err, "model", targetModel)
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

	// Send budget warning if present
	if budgetWarningRegen != "" {
		if err := sse.WriteWarning(budgetWarningRegen); err != nil {
			slog.Error("write budget warning failed", "error", err)
		}
	}

	var fullContent string
	var finalModel string
	var promptTokens, completionTokens, totalTokens int

	// Consume chunks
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

	// Save new assistant message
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

	// Record token usage for cost tracking
	if h.usageStore != nil && user != nil {
		// Log error if provider returned zero tokens - indicates cost tracking bypass
		if promptTokens == 0 && completionTokens == 0 {
			slog.Error("provider returned zero tokens - cost tracking bypassed", "provider_model", finalModel, "user", user.ID, "message", assistantMsg.ID)
		}
		recordUsage(r.Context(), h.usageStore, user.ID, conv, assistantMsg.ID, promptTokens, completionTokens, finalModel)
	}
}

// recordUsage is a helper to record token usage after saving an assistant message
func recordUsage(ctx context.Context, store UsageRecorder, userID uuid.UUID, conv *models.Conversation, messageID uuid.UUID, promptTokens, completionTokens int, fullModelID string) {
	// The model ID from the streaming response may be in different formats:
	// - "provider_name/model_id" (from our model picker, e.g. "gemini/models/gemini-2.5-flash")
	// - "models/gemini-2.5-flash" (raw from Gemini API — "models" is NOT a provider name)
	// - "tinyllama:latest" (raw from ramalama/vLLM — no "/" at all)
	// Strategy: pass empty provider and the raw model ID; let Record() look up by model_id alone
	providerName := ""
	modelID := fullModelID

	// If format is "real_provider/model_id", try splitting
	parts := strings.SplitN(fullModelID, "/", 2)
	if len(parts) == 2 && parts[0] != "models" {
		// First part is a real provider name (not the Gemini "models" prefix)
		providerName = parts[0]
		modelID = parts[1]
	}

	// Determine cost center from workspace
	costCenter := ""

	// Record usage — LookupCostRates falls back to model_id-only lookup
	if err := store.Record(ctx, userID, conv.WorkspaceID, providerName, modelID, conv.ID, messageID, promptTokens, completionTokens, costCenter); err != nil {
		slog.Warn("failed to record usage", "error", err, "provider", providerName, "model", modelID)
	}
}

// splitModelID splits "provider_name/model_id" format
func splitModelID(fullModelID string) (providerName, modelID string, err error) {
	parts := strings.SplitN(fullModelID, "/", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid model ID format: %s (expected provider/model)", fullModelID)
	}
	return parts[0], parts[1], nil
}

// BudgetChecker interface for budget enforcement
type BudgetChecker interface {
	GetUserBudget(ctx context.Context, userID uuid.UUID) (budget *float64, resetDay int, currentSpend float64, err error)
}

// checkUserBudget checks if user has exceeded or is approaching budget limit.
// Returns (exceeded bool, warningMessage string)
func checkUserBudget(ctx context.Context, store BudgetChecker, userID uuid.UUID) (exceeded bool, warning string) {
	budget, _, currentSpend, err := store.GetUserBudget(ctx, userID)
	if err != nil {
		slog.Warn("failed to check user budget", "user_id", userID, "error", err)
		return false, ""
	}

	if budget == nil {
		return false, ""
	}
	if *budget <= 0.0 {
		return false, ""
	}

	threshold := currentSpend / *budget

	if threshold >= 1.0 {
		return true, ""
	}
	if threshold >= 0.8 {
		return false, fmt.Sprintf("Approaching monthly budget limit (%.0f%% used)", threshold*100)
	}
	return false, ""
}

// RegisterMessageRoutes mounts message routes on the given router
func (h *MessageHandler) RegisterMessageRoutes(r chi.Router) {
	r.Post("/conversations/{id}/messages", h.HandleSendMessage)
	r.Post("/conversations/{id}/messages/regenerate", h.HandleRegenerateMessage)
	r.Post("/conversations/{id}/messages/insert", h.HandleInsertMessage)
	r.Get("/conversations/{id}/messages", h.HandleListMessages)
	r.Delete("/conversations/{id}/messages/{messageId}", h.HandleDeleteMessage)
	r.Get("/conversations/{id}/usage", h.HandleGetUsage)
}
