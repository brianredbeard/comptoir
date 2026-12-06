package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	mcpPkg "github.com/redhat/chatplatform/internal/mcp"
	"github.com/redhat/chatplatform/internal/mcpctrl"
	"github.com/redhat/chatplatform/internal/platform/llm"
	providerPkg "github.com/redhat/chatplatform/internal/platform/provider"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	gwpolicy "github.com/redhat/chatplatform/pkg/aigateway/policy"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// maxMessageBodyBytes caps the request body on chat message-write endpoints to
// bound memory use from a single request, matching the OpenAI-compatible surface.
const maxMessageBodyBytes = 4 << 20 // 4 MiB

// maxStreamDuration caps the wall-clock lifetime of a single SSE completion
// stream. The HTTP server leaves WriteTimeout unset so streams are not
// truncated mid-token, so this per-stream deadline bounds how long a stalled or
// endless upstream can hold a connection and its resources (TM-015).
const maxStreamDuration = 10 * time.Minute

// sanitizeStreamError logs err with the request's correlation ID and returns a
// generic client-facing message. Raw provider/upstream error text can disclose
// internal endpoints, credentials, or model wiring, so it must never reach the
// SSE client; operators correlate the client-visible ref to the server log
// (TM-013).
func sanitizeStreamError(r *http.Request, logMsg string, err error) string {
	reqID := chimw.GetReqID(r.Context())
	slog.Error(logMsg, "error", err, "request_id", reqID)
	if reqID != "" {
		return "upstream request failed (ref: " + reqID + ")"
	}
	return "upstream request failed"
}

// UsageRecorder records token usage for cost tracking
type UsageRecorder interface {
	Record(ctx context.Context, userID uuid.UUID, workspaceID *uuid.UUID, providerName, modelID string, conversationID, messageID uuid.UUID, inputTokens, outputTokens int) error
	ValidatePricing(ctx context.Context, fullModelID string) error
	GetUserBudget(ctx context.Context, userID uuid.UUID) (budget *float64, resetDay int, currentSpend float64, err error)
	GetActiveOverrideAmount(ctx context.Context, userID uuid.UUID) (overrideUSD *float64, err error)
}

// DeletedMessageResult contains deleted message data with context for admin review
type DeletedMessageResult struct {
	ID                uuid.UUID `json:"id"`
	ConversationID    uuid.UUID `json:"conversation_id"`
	ConversationTitle string    `json:"conversation_title"`
	Role              string    `json:"role"`
	Content           string    `json:"content"`
	ModelID           *string   `json:"model_id,omitempty"`
	DeletedAt         string    `json:"deleted_at"`
	UserEmail         string    `json:"user_email"`
}

// MessageStoreInterface defines message store methods
type MessageStoreInterface interface {
	Create(ctx context.Context, msg *models.Message) error
	ListByConversation(ctx context.Context, conversationID uuid.UUID, cursor *uuid.UUID, limit int) ([]*models.Message, error)
	BelongsToConversation(ctx context.Context, messageID, conversationID uuid.UUID) (bool, error)
	SoftDelete(ctx context.Context, id uuid.UUID) error
	GetConversationUsage(ctx context.Context, conversationID uuid.UUID) (int, error)
	ListDeletedMessages(ctx context.Context, limit, offset int) ([]DeletedMessageResult, int, error)
}

// DocumentStoreInterface defines document store methods needed by message handler
type DocumentStoreInterface interface {
	GetByID(ctx context.Context, id uuid.UUID) (*models.Document, error)
}

// AttachmentStoreInterface defines attachment store methods
type AttachmentStoreInterface interface {
	GetByID(ctx context.Context, id uuid.UUID) (*models.Attachment, error)
	ListByMessage(ctx context.Context, messageID uuid.UUID) ([]*models.Attachment, error)
	LinkToMessage(ctx context.Context, attachmentIDs []uuid.UUID, messageID uuid.UUID) error
}

// MessageHandler handles message endpoints
type MessageHandler struct {
	msgStore      MessageStoreInterface
	convStore     ConversationStoreInterface
	registry      *llm.ProviderRegistry
	checker       rebac.Checker
	ragClient     RAGRetriever
	limitGetter   LimitGetter
	attStore      AttachmentStoreInterface
	usageStore    UsageRecorder
	uploadDir     string
	resizeCache   sync.Map // map[string]string - caches resized image data URLs
	mcpStore      *mcpctrl.Store
	mcpFactory    *mcpPkg.SessionFactory
	docScopeStore *DocumentScopeStore
	docStore      DocumentStoreInterface
	guardrails    GuardrailEvaluator
}

// GuardrailEvaluator evaluates workspace guardrail rules. The gateway package
// implements this against the same rule store used by /openai/v1.
type GuardrailEvaluator interface {
	EvaluateChat(ctx context.Context, workspaceID uuid.UUID, texts []string, maxTokens *int) error
}

// NewMessageHandler creates a new message handler
func NewMessageHandler(msgStore MessageStoreInterface, convStore ConversationStoreInterface, registry *llm.ProviderRegistry, checker rebac.Checker, ragClient RAGRetriever, limitGetter LimitGetter) *MessageHandler {
	// A nil *provider.RAGClient passed into an interface is a non-nil interface;
	// normalize it so the `ragClient != nil` guards are meaningful.
	if c, ok := ragClient.(*providerPkg.RAGClient); ok && c == nil {
		ragClient = nil
	}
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

// WithGuardrailEvaluator wires workspace guardrails into the native chat path.
func (h *MessageHandler) WithGuardrailEvaluator(g GuardrailEvaluator) *MessageHandler {
	h.guardrails = g
	return h
}

// WithUsageStore sets the usage store for cost tracking
func (h *MessageHandler) WithUsageStore(store UsageRecorder) *MessageHandler {
	h.usageStore = store
	return h
}

// WithUploadDir sets the upload directory for reading image attachments
func (h *MessageHandler) WithUploadDir(dir string) *MessageHandler {
	h.uploadDir = dir
	return h
}

// WithMCPStore sets the MCP store for tool routing queries
func (h *MessageHandler) WithMCPStore(store *mcpctrl.Store) *MessageHandler {
	h.mcpStore = store
	return h
}

// WithMCPSessionFactory sets the MCP session factory for tool execution
func (h *MessageHandler) WithMCPSessionFactory(factory *mcpPkg.SessionFactory) *MessageHandler {
	h.mcpFactory = factory
	return h
}

// WithDocumentScopeStore sets the store for focused document scope persistence
func (h *MessageHandler) WithDocumentScopeStore(store *DocumentScopeStore) *MessageHandler {
	h.docScopeStore = store
	return h
}

// WithDocumentStore sets the document store for focused doc validation
func (h *MessageHandler) WithDocumentStore(store DocumentStoreInterface) *MessageHandler {
	h.docStore = store
	return h
}

// canUseWorkspaceDocuments reports whether the caller may retrieve the
// workspace's document corpus. RAG retrieval is workspace-scoped in the sidecar
// but the sidecar has no principal, so the API must authorize it here. Fails
// closed: a nil checker, a checker error, or a denied check returns false.
// evaluateGuardrails runs workspace guardrail rules against every model-bound
// text, including RAG context, attachment text, system prompts, and history.
// It fails closed on evaluation errors.
func (h *MessageHandler) evaluateGuardrails(ctx context.Context, conv *models.Conversation, msgs []providers.Message) error {
	if h.guardrails == nil || conv == nil || conv.WorkspaceID == nil {
		return nil
	}
	texts := make([]string, 0, len(msgs))
	for _, m := range msgs {
		if text := gwpolicy.ExtractText(m.Content); text != "" {
			texts = append(texts, text)
		}
	}
	return h.guardrails.EvaluateChat(ctx, *conv.WorkspaceID, texts, nil)
}

func (h *MessageHandler) canUseWorkspaceDocuments(ctx context.Context, userID, workspaceID uuid.UUID) bool {
	if h.checker == nil {
		return false
	}
	allowed, err := h.checker.Check(ctx, rebac.CheckRequest{
		ResourceType: "workspace",
		ResourceID:   workspaceID.String(),
		Permission:   "use_documents",
		SubjectType:  "user",
		SubjectID:    userID.String(),
	})
	return err == nil && allowed
}

// SendMessageRequest is the request body for sending a message
type SendMessageRequest struct {
	Content             string   `json:"content"`
	AttachmentIDs       []string `json:"attachment_ids,omitempty"`
	FocusedDocumentIDs  []string `json:"focused_document_ids,omitempty"`
	IncludeImageHistory *bool    `json:"include_image_history,omitempty"`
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

	// Authorization check — need edit permission to send messages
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

	conv, err := h.convStore.GetByID(r.Context(), convID)
	if err != nil || conv == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
	}

	// Resolve workspace-document access once. Conversation membership does not
	// imply access to the workspace's document corpus.
	canUseDocs := conv.WorkspaceID != nil && h.canUseWorkspaceDocuments(r.Context(), user.ID, *conv.WorkspaceID)

	r.Body = http.MaxBytesReader(w, r.Body, maxMessageBodyBytes)
	var req SendMessageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	if req.Content == "" {
		api.WriteError(w, http.StatusBadRequest, "EMPTY_MESSAGE", "message content is required")
		return
	}

	// Validate pricing before provider calls (prevents unpriced model usage)
	if h.usageStore != nil {
		if err := h.usageStore.ValidatePricing(r.Context(), conv.ModelID); err != nil {
			api.WriteError(w, http.StatusFailedDependency, "MODEL_PRICING_UNCONFIGURED", "model pricing is not configured")
			return
		}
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

	// Validate focused document IDs if provided. A caller without
	// workspace#use_documents must not be able to probe or retrieve workspace
	// documents through the focused-document path either.
	if len(req.FocusedDocumentIDs) > 0 && !canUseDocs {
		api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "document access denied")
		return
	}
	var focusedDocIDs []uuid.UUID
	if len(req.FocusedDocumentIDs) > 0 && h.docStore != nil {
		for _, idStr := range req.FocusedDocumentIDs {
			docID, err := uuid.Parse(idStr)
			if err != nil {
				api.WriteError(w, http.StatusBadRequest, "INVALID_DOCUMENT_ID", "invalid document ID format")
				return
			}
			doc, err := h.docStore.GetByID(r.Context(), docID)
			if err != nil || doc == nil {
				api.WriteError(w, http.StatusBadRequest, "INVALID_DOCUMENT", "document not found")
				return
			}
			if doc.Status != "ready" {
				api.WriteError(w, http.StatusBadRequest, "DOCUMENT_NOT_READY", "document is not ready for retrieval")
				return
			}
			if conv.WorkspaceID == nil || doc.WorkspaceID != *conv.WorkspaceID {
				api.WriteError(w, http.StatusBadRequest, "DOCUMENT_WORKSPACE_MISMATCH", "document does not belong to conversation workspace")
				return
			}
			focusedDocIDs = append(focusedDocIDs, docID)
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

	// Persist focused document scopes — required for regeneration to preserve scope
	if len(focusedDocIDs) > 0 && h.docScopeStore != nil {
		if err := h.docScopeStore.Save(r.Context(), userMsg.ID, focusedDocIDs); err != nil {
			slog.Error("save document scopes failed", "error", err)
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to save document scope")
			return
		}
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
		if exceeded, warning, err := checkUserBudget(r.Context(), h.usageStore, user.ID); err != nil {
			slog.Error("budget check failed", "user_id", user.ID, "error", err)
			api.WriteError(w, http.StatusServiceUnavailable, "BUDGET_UNAVAILABLE", "budget check unavailable")
			return
		} else if exceeded {
			api.WriteError(w, http.StatusPaymentRequired, "BUDGET_EXCEEDED", "Monthly budget exceeded")
			return
		} else if warning != "" {
			budgetWarning = warning
		}
	}
	if exceeded, warning, err := checkWorkspaceBudget(r.Context(), h.usageStore, conv.WorkspaceID); err != nil {
		slog.Error("workspace budget check failed", "workspace_id", conv.WorkspaceID, "error", err)
		api.WriteError(w, http.StatusServiceUnavailable, "BUDGET_UNAVAILABLE", "budget check unavailable")
		return
	} else if exceeded {
		api.WriteError(w, http.StatusPaymentRequired, "BUDGET_EXCEEDED", "Workspace budget exceeded")
		return
	} else if warning != "" && budgetWarning == "" {
		budgetWarning = warning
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

	// Inject RAG context from workspace documents (scoped to focused docs if provided).
	// The workspace must authorize document use for THIS caller; conversation
	// membership alone must never expose the workspace document corpus.
	if canUseDocs && h.ragClient != nil {
		var focusedDocIDStrs []string
		for _, id := range focusedDocIDs {
			focusedDocIDStrs = append(focusedDocIDStrs, id.String())
		}
		ragMsgs, err := BuildRAGContext(r.Context(), h.ragClient, req.Content, conv.WorkspaceID.String(), focusedDocIDStrs)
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

	// Default to including image history unless explicitly disabled
	includeImageHistory := true
	if req.IncludeImageHistory != nil {
		includeImageHistory = *req.IncludeImageHistory
	}

	for _, msg := range history {
		content := msg.Content
		var imageParts []providers.ContentPart

		// Augment content with attachments
		if h.attStore != nil && msg.Role == "user" {
			atts, err := h.attStore.ListByMessage(r.Context(), msg.ID)
			if err == nil && len(atts) > 0 {
				var attachmentContext []string
				for _, att := range atts {
					// Text attachments: prepend extracted content as before
					if att.Mode == "full" && att.ExtractedContent != nil && *att.ExtractedContent != "" {
						attachmentContext = append(attachmentContext, fmt.Sprintf("[Attachment: %s]\n%s", att.Filename, *att.ExtractedContent))
					}

					// Image attachments: build ContentPart (if history enabled or current message)
					if att.Category == "image" && h.uploadDir != "" {
						// Skip historical images if toggle is off
						if !includeImageHistory && msg.ID != userMsg.ID {
							continue
						}

						// Check cache first
						cacheKey := att.StoragePath
						var dataURL string
						if cached, ok := h.resizeCache.Load(cacheKey); ok {
							dataURL = cached.(string)
						} else {
							var err error
							dataURL, err = ReadImageAsDataURL(filepath.Join(h.uploadDir, att.StoragePath), 2048)
							if err != nil {
								slog.Warn("skip image attachment", "error", err, "filename", att.Filename, "message_id", msg.ID)
								continue
							}
							h.resizeCache.Store(cacheKey, dataURL)
						}
						imageParts = append(imageParts, providers.ContentPart{
							Type:     "image_url",
							ImageURL: &providers.ImageURL{URL: dataURL},
						})
					}
				}
				if len(attachmentContext) > 0 {
					content = strings.Join(attachmentContext, "\n\n") + "\n\n" + content
				}
			}
		}

		// Build message: use ContentPart if images present, otherwise plain string
		if len(imageParts) > 0 {
			parts := []providers.ContentPart{{Type: "text", Text: content}}
			parts = append(parts, imageParts...)
			llmMessages = append(llmMessages, providers.Message{
				Role:    msg.Role,
				Content: parts,
			})
		} else {
			llmMessages = append(llmMessages, providers.Message{
				Role:    msg.Role,
				Content: content,
			})
		}
	}

	if err := h.evaluateGuardrails(r.Context(), conv, llmMessages); err != nil {
		if errors.Is(err, core.ErrGuardrailViolation) {
			api.WriteError(w, http.StatusForbidden, "GUARDRAIL_VIOLATION", err.Error())
		} else {
			slog.Error("guardrail evaluation failed", "error", err, "conversation_id", convID)
			api.WriteError(w, http.StatusServiceUnavailable, "GUARDRAIL_UNAVAILABLE", "guardrail evaluation unavailable")
		}
		return
	}

	// Get provider for this model
	provider, _, modelID, err := h.registry.GetProviderForModel(r.Context(), conv.ModelID)
	if err != nil {
		slog.Error("get provider failed", "error", err, "model", conv.ModelID)
		api.WriteError(w, http.StatusServiceUnavailable, "PROVIDER_UNAVAILABLE", "provider not available")
		return
	}

	// Build streaming request
	params := providers.CompletionParams{
		Model:         modelID,
		Messages:      llmMessages,
		StreamOptions: &providers.StreamOptions{IncludeUsage: true},
	}

	// MCP tool discovery — add tools to params if model supports them
	var toolRouting map[string]mcpctrl.ToolRouting
	if h.mcpStore != nil && h.mcpFactory != nil {
		tools, routing, err := h.mcpStore.GetToolsForConversation(r.Context(), conv.ModelID, conv.WorkspaceID)
		if err != nil {
			slog.Warn("MCP tool discovery failed, proceeding without tools", "error", err)
		} else if len(tools) > 0 {
			// Convert mcpctrl.Tool to providers.Tool
			providerTools := make([]providers.Tool, 0, len(tools))
			for _, t := range tools {
				providerTools = append(providerTools, providers.Tool{
					Type: t.Type,
					Function: providers.Function{
						Name:        t.Function.Name,
						Description: t.Function.Description,
						Parameters:  t.Function.Parameters,
					},
				})
			}
			params.Tools = providerTools
			toolRouting = routing
		}
	}

	// Commit to SSE response
	sse, err := NewSSEWriter(w)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "STREAM_ERROR", "streaming not supported")
		return
	}

	// Cap the total streaming wall-clock (TM-015). Used for the provider stream
	// calls below; post-stream DB writes keep using r.Context().
	streamCtx, cancelStream := context.WithTimeout(r.Context(), maxStreamDuration)
	defer cancelStream()

	// Send budget warning if present
	if budgetWarning != "" {
		if err := sse.WriteWarning(budgetWarning); err != nil {
			slog.Error("write budget warning failed", "error", err)
		}
	}

	var fullContent string
	var finalModel string
	var promptTokens, completionTokens, totalTokens int

	// Use tool-call loop if MCP tools are available
	if len(toolRouting) > 0 && h.mcpFactory != nil {
		userToken := auth.AccessTokenFromContext(r.Context())

		// Build server defs map for tool execution
		serverDefs := make(map[uuid.UUID]interface{})
		for _, rt := range toolRouting {
			if _, exists := serverDefs[rt.ServerID]; !exists {
				def, err := h.mcpStore.GetByID(r.Context(), rt.ServerID)
				if err == nil && def != nil {
					serverDefs[rt.ServerID] = def
				}
			}
		}

		loopSSE := &toolLoopSSEAdapter{sse: sse}
		loopFactory := &toolLoopFactoryAdapter{factory: h.mcpFactory}

		loopParams := mcpPkg.StreamWithToolLoopParams{
			Provider:        provider,
			Params:          params,
			SSE:             loopSSE,
			SessionFactory:  loopFactory,
			ToolRouting:     toolRouting,
			ServerDefs:      serverDefs,
			UserAccessToken: userToken,
			MaxIterations:   10,
			MaxToolTokens:   32000, // Safe default
			Checker:         h.checker,
			UserID:          user.ID,
		}

		content, model, usage, err := mcpPkg.StreamWithToolLoop(streamCtx, loopParams)
		if err != nil {
			sse.WriteError("STREAM_ERROR", sanitizeStreamError(r, "tool loop error", err))
			return
		}

		fullContent = content
		finalModel = model
		if usage != nil {
			promptTokens = usage.PromptTokens
			completionTokens = usage.CompletionTokens
			totalTokens = usage.TotalTokens
		}
	} else {
		// Standard streaming without tools
		chunks, errs := provider.CompletionStream(streamCtx, params)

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

		if err := <-errs; err != nil {
			sse.WriteError("STREAM_ERROR", sanitizeStreamError(r, "stream error", err))
			return
		}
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
	var tokenCountPtr *int
	if totalTokens > 0 {
		tokenCountPtr = &totalTokens
	}
	assistantMsg := &models.Message{
		ConversationID: convID,
		Role:           "assistant",
		Content:        fullContent,
		ModelID:        finalModel,
		TokenCount:     tokenCountPtr,
	}
	if err := h.msgStore.Create(r.Context(), assistantMsg); err != nil {
		slog.Error("save assistant message failed", "error", err)
	}

	// Record token usage for cost tracking
	if h.usageStore != nil && user != nil {
		if promptTokens == 0 && completionTokens == 0 {
			slog.Warn("provider returned zero tokens - cost tracking may be inaccurate", "provider_model", finalModel, "user", user.ID, "message", assistantMsg.ID)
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

	// Authorization check — need view permission to list messages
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

	r.Body = http.MaxBytesReader(w, r.Body, maxMessageBodyBytes)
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

	// Authorization check — need edit permission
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

	// Authorization check — need edit permission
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

	// Authorization check — need view permission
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

// HandleListDeletedMessages returns soft-deleted messages for admin compliance review
func (h *MessageHandler) HandleListDeletedMessages(w http.ResponseWriter, r *http.Request) {
	// Admin-only access enforced by middleware (admin.AdminOnly)

	// Parse pagination params
	limit := 50
	offset := 0
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 && parsed <= 200 {
			limit = parsed
		}
	}
	if offsetStr := r.URL.Query().Get("offset"); offsetStr != "" {
		if parsed, err := strconv.Atoi(offsetStr); err == nil && parsed >= 0 {
			offset = parsed
		}
	}

	// Query deleted messages
	messages, total, err := h.msgStore.ListDeletedMessages(r.Context(), limit, offset)
	if err != nil {
		slog.Error("list deleted messages failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list deleted messages")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"messages": messages,
		"total":    total,
	})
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

	// Authorization check — need edit permission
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

	conv, err := h.convStore.GetByID(r.Context(), convID)
	if err != nil || conv == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
	}

	canUseDocs := conv.WorkspaceID != nil && h.canUseWorkspaceDocuments(r.Context(), user.ID, *conv.WorkspaceID)

	r.Body = http.MaxBytesReader(w, r.Body, maxMessageBodyBytes)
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

	// Validate pricing before provider calls (prevents unpriced model usage)
	if h.usageStore != nil {
		if err := h.usageStore.ValidatePricing(r.Context(), targetModel); err != nil {
			api.WriteError(w, http.StatusFailedDependency, "MODEL_PRICING_UNCONFIGURED", "model pricing is not configured")
			return
		}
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
		if exceeded, warning, err := checkUserBudget(r.Context(), h.usageStore, user.ID); err != nil {
			slog.Error("budget check failed", "user_id", user.ID, "error", err)
			api.WriteError(w, http.StatusServiceUnavailable, "BUDGET_UNAVAILABLE", "budget check unavailable")
			return
		} else if exceeded {
			api.WriteError(w, http.StatusPaymentRequired, "BUDGET_EXCEEDED", "Monthly budget exceeded")
			return
		} else if warning != "" {
			budgetWarningRegen = warning
		}
	}
	if exceeded, warning, err := checkWorkspaceBudget(r.Context(), h.usageStore, conv.WorkspaceID); err != nil {
		slog.Error("workspace budget check failed", "workspace_id", conv.WorkspaceID, "error", err)
		api.WriteError(w, http.StatusServiceUnavailable, "BUDGET_UNAVAILABLE", "budget check unavailable")
		return
	} else if exceeded {
		api.WriteError(w, http.StatusPaymentRequired, "BUDGET_EXCEEDED", "Workspace budget exceeded")
		return
	} else if warning != "" && budgetWarningRegen == "" {
		budgetWarningRegen = warning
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

	// Inject RAG context from workspace documents. Re-authorize on every
	// regeneration: the conversation may have been moved since the last turn.
	if canUseDocs && h.ragClient != nil {
		// Get content and focused doc scope from the last user message for RAG query
		var lastUserContent string
		var lastUserMsgID uuid.UUID
		for i := len(history) - 1; i >= 0; i-- {
			if history[i].Role == "user" {
				lastUserContent = history[i].Content
				lastUserMsgID = history[i].ID
				break
			}
		}
		if lastUserContent != "" {
			// Load focused document scope from the original message
			var regenFocusedDocIDs []string
			if h.docScopeStore != nil {
				scopeIDs, err := h.docScopeStore.GetByMessage(r.Context(), lastUserMsgID)
				if err != nil {
					slog.Warn("load document scopes failed", "error", err)
				} else {
					for _, id := range scopeIDs {
						regenFocusedDocIDs = append(regenFocusedDocIDs, id.String())
					}
				}
			}
			ragMsgs, err := BuildRAGContext(r.Context(), h.ragClient, lastUserContent, conv.WorkspaceID.String(), regenFocusedDocIDs)
			if err != nil {
				slog.Warn("RAG context retrieval failed", "error", err)
			} else if len(ragMsgs) > 0 {
				llmMessages = append(llmMessages, ragMsgs...)
			}
		}
	}

	// Add message history (regenerate always includes all images)
	for _, msg := range history {
		content := msg.Content
		var imageParts []providers.ContentPart

		// Augment with attachments
		if h.attStore != nil && msg.Role == "user" {
			atts, err := h.attStore.ListByMessage(r.Context(), msg.ID)
			if err == nil && len(atts) > 0 {
				var attachmentContext []string
				for _, att := range atts {
					// Text attachments
					if att.Mode == "full" && att.ExtractedContent != nil && *att.ExtractedContent != "" {
						attachmentContext = append(attachmentContext, fmt.Sprintf("[Attachment: %s]\n%s", att.Filename, *att.ExtractedContent))
					}

					// Image attachments (always include for regenerate)
					if att.Category == "image" && h.uploadDir != "" {
						cacheKey := att.StoragePath
						var dataURL string
						if cached, ok := h.resizeCache.Load(cacheKey); ok {
							dataURL = cached.(string)
						} else {
							var err error
							dataURL, err = ReadImageAsDataURL(filepath.Join(h.uploadDir, att.StoragePath), 2048)
							if err != nil {
								slog.Warn("skip image attachment", "error", err, "filename", att.Filename, "message_id", msg.ID)
								continue
							}
							h.resizeCache.Store(cacheKey, dataURL)
						}
						imageParts = append(imageParts, providers.ContentPart{
							Type:     "image_url",
							ImageURL: &providers.ImageURL{URL: dataURL},
						})
					}
				}
				if len(attachmentContext) > 0 {
					content = strings.Join(attachmentContext, "\n\n") + "\n\n" + content
				}
			}
		}

		// Build message: use ContentPart if images present, otherwise plain string
		if len(imageParts) > 0 {
			parts := []providers.ContentPart{{Type: "text", Text: content}}
			parts = append(parts, imageParts...)
			llmMessages = append(llmMessages, providers.Message{
				Role:    msg.Role,
				Content: parts,
			})
		} else {
			llmMessages = append(llmMessages, providers.Message{
				Role:    msg.Role,
				Content: content,
			})
		}
	}

	if err := h.evaluateGuardrails(r.Context(), conv, llmMessages); err != nil {
		if errors.Is(err, core.ErrGuardrailViolation) {
			api.WriteError(w, http.StatusForbidden, "GUARDRAIL_VIOLATION", err.Error())
		} else {
			slog.Error("guardrail evaluation failed", "error", err, "conversation_id", convID)
			api.WriteError(w, http.StatusServiceUnavailable, "GUARDRAIL_UNAVAILABLE", "guardrail evaluation unavailable")
		}
		return
	}

	// Get provider for target model
	provider, _, modelID, err := h.registry.GetProviderForModel(r.Context(), targetModel)
	if err != nil {
		slog.Error("get provider failed", "error", err, "model", targetModel)
		api.WriteError(w, http.StatusServiceUnavailable, "PROVIDER_UNAVAILABLE", "provider not available")
		return
	}

	// Build streaming request
	params := providers.CompletionParams{
		Model:         modelID,
		Messages:      llmMessages,
		StreamOptions: &providers.StreamOptions{IncludeUsage: true},
	}

	// MCP tool discovery for regeneration
	var regenToolRouting map[string]mcpctrl.ToolRouting
	if h.mcpStore != nil && h.mcpFactory != nil {
		tools, routing, err := h.mcpStore.GetToolsForConversation(r.Context(), targetModel, conv.WorkspaceID)
		if err != nil {
			slog.Warn("MCP tool discovery failed during regeneration", "error", err)
		} else if len(tools) > 0 {
			providerTools := make([]providers.Tool, 0, len(tools))
			for _, t := range tools {
				providerTools = append(providerTools, providers.Tool{
					Type: t.Type,
					Function: providers.Function{
						Name:        t.Function.Name,
						Description: t.Function.Description,
						Parameters:  t.Function.Parameters,
					},
				})
			}
			params.Tools = providerTools
			regenToolRouting = routing
		}
	}

	// Commit to SSE response
	sse, err := NewSSEWriter(w)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "STREAM_ERROR", "streaming not supported")
		return
	}

	// Cap the total streaming wall-clock (TM-015). Used for the provider stream
	// calls below; post-stream DB writes keep using r.Context().
	streamCtx, cancelStream := context.WithTimeout(r.Context(), maxStreamDuration)
	defer cancelStream()

	// Send budget warning if present
	if budgetWarningRegen != "" {
		if err := sse.WriteWarning(budgetWarningRegen); err != nil {
			slog.Error("write budget warning failed", "error", err)
		}
	}

	var fullContent string
	var finalModel string
	var promptTokens, completionTokens, totalTokens int

	// Use tool-call loop if MCP tools are available
	if len(regenToolRouting) > 0 && h.mcpFactory != nil {
		userToken := auth.AccessTokenFromContext(r.Context())

		serverDefs := make(map[uuid.UUID]interface{})
		for _, rt := range regenToolRouting {
			if _, exists := serverDefs[rt.ServerID]; !exists {
				def, err := h.mcpStore.GetByID(r.Context(), rt.ServerID)
				if err == nil && def != nil {
					serverDefs[rt.ServerID] = def
				}
			}
		}

		loopSSE := &toolLoopSSEAdapter{sse: sse}
		loopFactory := &toolLoopFactoryAdapter{factory: h.mcpFactory}

		loopParams := mcpPkg.StreamWithToolLoopParams{
			Provider:        provider,
			Params:          params,
			SSE:             loopSSE,
			SessionFactory:  loopFactory,
			ToolRouting:     regenToolRouting,
			ServerDefs:      serverDefs,
			UserAccessToken: userToken,
			MaxIterations:   10,
			MaxToolTokens:   32000,
			Checker:         h.checker,
			UserID:          user.ID,
		}

		content, model, usage, err := mcpPkg.StreamWithToolLoop(streamCtx, loopParams)
		if err != nil {
			sse.WriteError("STREAM_ERROR", sanitizeStreamError(r, "tool loop error during regeneration", err))
			return
		}

		fullContent = content
		finalModel = model
		if usage != nil {
			promptTokens = usage.PromptTokens
			completionTokens = usage.CompletionTokens
			totalTokens = usage.TotalTokens
		}
	} else {
		// Standard streaming without tools
		chunks, errs := provider.CompletionStream(streamCtx, params)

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

		if err := <-errs; err != nil {
			sse.WriteError("STREAM_ERROR", sanitizeStreamError(r, "stream error", err))
			return
		}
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
	var regenTokenCountPtr *int
	if totalTokens > 0 {
		regenTokenCountPtr = &totalTokens
	}
	assistantMsg := &models.Message{
		ConversationID: convID,
		Role:           "assistant",
		Content:        fullContent,
		ModelID:        finalModel,
		TokenCount:     regenTokenCountPtr,
	}
	if err := h.msgStore.Create(r.Context(), assistantMsg); err != nil {
		slog.Error("save assistant message failed", "error", err)
	}

	// Record token usage for cost tracking
	if h.usageStore != nil && user != nil {
		if promptTokens == 0 && completionTokens == 0 {
			slog.Warn("provider returned zero tokens - cost tracking may be inaccurate", "provider_model", finalModel, "user", user.ID, "message", assistantMsg.ID)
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

	// Record usage — attribution is now handled inside Record()
	if err := store.Record(ctx, userID, conv.WorkspaceID, providerName, modelID, conv.ID, messageID, promptTokens, completionTokens); err != nil {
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
	GetActiveOverrideAmount(ctx context.Context, userID uuid.UUID) (overrideUSD *float64, err error)
}

type workspaceBudgetChecker interface {
	CheckWorkspaceBudget(context.Context, uuid.UUID) (bool, string, error)
}

// checkWorkspaceBudget enforces a workspace budget on the native chat path.
// No-op when the recorder does not implement the interface (e.g. test mocks).
func checkWorkspaceBudget(ctx context.Context, store UsageRecorder, workspaceID *uuid.UUID) (bool, string, error) {
	if store == nil || workspaceID == nil {
		return false, "", nil
	}
	checker, ok := store.(workspaceBudgetChecker)
	if !ok {
		return false, "", nil
	}
	return checker.CheckWorkspaceBudget(ctx, *workspaceID)
}

// checkUserBudget checks if user has exceeded or is approaching budget limit.
// Returns (exceeded bool, warningMessage string)
func checkUserBudget(ctx context.Context, store BudgetChecker, userID uuid.UUID) (exceeded bool, warning string, err error) {
	// Check for active override first. Failure to read the override is not fatal
	// (the base budget still applies), but failure to read the base budget is:
	// a budget control must fail closed.
	overrideAmount, overrideErr := store.GetActiveOverrideAmount(ctx, userID)
	if overrideErr != nil {
		slog.Warn("failed to check budget override", "user_id", userID, "error", overrideErr)
	}

	budget, _, currentSpend, err := store.GetUserBudget(ctx, userID)
	if err != nil {
		slog.Warn("failed to check user budget", "user_id", userID, "error", err)
		return false, "", err
	}

	// Use override if active, else use base budget
	effectiveBudget := budget
	if overrideAmount != nil {
		effectiveBudget = overrideAmount
	}

	if effectiveBudget == nil {
		return false, "", nil
	}
	if *effectiveBudget <= 0.0 {
		return false, "", nil
	}

	threshold := currentSpend / *effectiveBudget

	if threshold >= 1.0 {
		return true, "", nil
	}
	if threshold >= 0.8 {
		return false, fmt.Sprintf("Approaching monthly budget limit (%.0f%% used)", threshold*100), nil
	}
	return false, "", nil
}

// RegisterMessageRoutes mounts message routes on the given router
// toolLoopSSEAdapter adapts chat.SSEWriter to mcp.SSEWriter interface
type toolLoopSSEAdapter struct {
	sse *SSEWriter
}

func (a *toolLoopSSEAdapter) WriteToken(content string) error   { return a.sse.WriteToken(content) }
func (a *toolLoopSSEAdapter) WriteDone(event interface{}) error { return nil } // handled by caller
func (a *toolLoopSSEAdapter) WriteError(code, message string) error {
	return a.sse.WriteError(code, message)
}
func (a *toolLoopSSEAdapter) WriteWarning(message string) error    { return a.sse.WriteWarning(message) }
func (a *toolLoopSSEAdapter) WriteToolCall(data interface{}) error { return a.sse.WriteToolCall(data) }
func (a *toolLoopSSEAdapter) WriteToolResult(data interface{}) error {
	return a.sse.WriteToolResult(data)
}

// toolLoopFactoryAdapter adapts mcp.SessionFactory to mcp.ToolLoopSessionFactory interface
type toolLoopFactoryAdapter struct {
	factory *mcpPkg.SessionFactory
}

func (a *toolLoopFactoryAdapter) CreateSession(ctx context.Context, serverDef interface{}, userAccessToken string) (mcpPkg.ToolLoopSession, error) {
	def, ok := serverDef.(*models.MCPServerDefinition)
	if !ok {
		return nil, fmt.Errorf("invalid server definition type")
	}
	adapter, err := a.factory.CreateSession(ctx, def, userAccessToken)
	if err != nil {
		return nil, err
	}
	return &toolLoopSessionWrapper{adapter: adapter}, nil
}

// toolLoopSessionWrapper wraps SessionAdapter to implement ToolLoopSession
type toolLoopSessionWrapper struct {
	adapter *mcpPkg.SessionAdapter
}

func (w *toolLoopSessionWrapper) CallTool(ctx context.Context, name string, args map[string]interface{}) (string, error) {
	return w.adapter.CallTool(ctx, name, args)
}

func (w *toolLoopSessionWrapper) Close() error {
	return w.adapter.Close()
}

func (h *MessageHandler) RegisterMessageRoutes(r chi.Router) {
	r.Post("/conversations/{id}/messages", h.HandleSendMessage)
	r.Post("/conversations/{id}/messages/regenerate", h.HandleRegenerateMessage)
	r.Post("/conversations/{id}/messages/insert", h.HandleInsertMessage)
	r.Get("/conversations/{id}/messages", h.HandleListMessages)
	r.Delete("/conversations/{id}/messages/{messageId}", h.HandleDeleteMessage)
	r.Get("/conversations/{id}/usage", h.HandleGetUsage)
}

// RegisterAdminMessageRoutes mounts admin message routes
func (h *MessageHandler) RegisterAdminMessageRoutes(r chi.Router, adminOnly func(http.Handler) http.Handler) {
	r.With(adminOnly).Get("/admin/messages/deleted", h.HandleListDeletedMessages)
}
