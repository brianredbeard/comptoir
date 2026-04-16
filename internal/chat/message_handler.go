package chat

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/platform/provider"
	pb "github.com/redhat/chatplatform/internal/platform/provider/gen/chatplatform/provider/v1"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// MessageHandler handles message endpoints
type MessageHandler struct {
	msgStore       *MessageStore
	convStore      *Store
	providerClient *provider.Client
}

// NewMessageHandler creates a new message handler
func NewMessageHandler(msgStore *MessageStore, convStore *Store, providerClient *provider.Client) *MessageHandler {
	return &MessageHandler{
		msgStore:       msgStore,
		convStore:      convStore,
		providerClient: providerClient,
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

	// Verify conversation ownership
	conv, err := h.convStore.GetByID(r.Context(), convID, user.ID)
	if err != nil {
		slog.Error("get conversation failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to get conversation")
		return
	}
	if conv == nil {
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

	// Check if streaming requested
	if r.Header.Get("Accept") != "text/event-stream" {
		// Non-streaming: return the saved message
		api.WriteJSON(w, http.StatusCreated, userMsg)
		return
	}

	// Streaming response via SSE
	if h.providerClient == nil {
		api.WriteError(w, http.StatusServiceUnavailable, "SIDECAR_UNAVAILABLE", "AI sidecar is not connected")
		return
	}

	// Build chat history
	history, err := h.msgStore.ListByConversation(r.Context(), convID, nil, 100)
	if err != nil {
		slog.Error("load chat history failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to load chat history")
		return
	}

	// Convert to gRPC messages
	grpcMessages := make([]*pb.Message, 0, len(history))
	for _, msg := range history {
		grpcMessages = append(grpcMessages, &pb.Message{
			Role:    msg.Role,
			Content: msg.Content,
		})
	}

	// Build streaming request
	streamReq := &pb.ChatStreamRequest{
		Model:    conv.ModelID,
		Messages: grpcMessages,
	}
	if conv.SystemPrompt != "" {
		streamReq.SystemPrompt = &conv.SystemPrompt
	}

	// Start SSE
	sse, err := NewSSEWriter(w)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "STREAM_ERROR", "streaming not supported")
		return
	}

	// Stream from sidecar
	chunks, errs := h.providerClient.ChatStream(r.Context(), streamReq)

	var fullContent string
	var finalModel string
	var totalTokens int

	for chunk := range chunks {
		if chunk.Content != "" {
			fullContent += chunk.Content
			if err := sse.WriteToken(chunk.Content); err != nil {
				slog.Error("write SSE token failed", "error", err)
				return
			}
		}

		if chunk.Done {
			finalModel = chunk.Model
			if chunk.Usage != nil {
				totalTokens = int(chunk.Usage.TotalTokens)
			}
			if err := sse.WriteDone(DoneEvent{
				Model:            chunk.Model,
				PromptTokens:     int(chunk.Usage.GetPromptTokens()),
				CompletionTokens: int(chunk.Usage.GetCompletionTokens()),
				TotalTokens:      int(chunk.Usage.GetTotalTokens()),
			}); err != nil {
				slog.Error("write SSE done failed", "error", err)
				return
			}
		}
	}

	// Check for stream errors
	if err := <-errs; err != nil {
		slog.Error("stream error", "error", err)
		sse.WriteError("STREAM_ERROR", err.Error())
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

	// Verify ownership
	conv, err := h.convStore.GetByID(r.Context(), convID, user.ID)
	if err != nil || conv == nil {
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

// RegisterMessageRoutes mounts message routes on the given router
func (h *MessageHandler) RegisterMessageRoutes(r chi.Router) {
	r.Post("/conversations/{id}/messages", h.HandleSendMessage)
	r.Get("/conversations/{id}/messages", h.HandleListMessages)
}
