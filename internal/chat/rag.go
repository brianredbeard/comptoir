package chat

import (
	"context"
	"fmt"
	"strings"

	"github.com/mozilla-ai/any-llm-go/providers"
	providerPkg "github.com/redhat/chatplatform/internal/platform/provider"
)

// BuildRAGContext retrieves relevant document chunks and formats them as context messages
func BuildRAGContext(ctx context.Context, ragClient *providerPkg.RAGClient, query string, workspaceID string, focusedDocIDs []string) ([]providers.Message, error) {
	if ragClient == nil || workspaceID == "" {
		return nil, nil
	}

	chunks, err := ragClient.Retrieve(ctx, query, 5, workspaceID, focusedDocIDs)
	if err != nil {
		return nil, fmt.Errorf("RAG retrieve: %w", err)
	}

	if len(chunks) == 0 {
		return nil, nil
	}

	// Format retrieved chunks as context
	var contextParts []string
	for _, c := range chunks {
		contextParts = append(contextParts, fmt.Sprintf("[From %s] %s", c.Filename, c.Content))
	}

	contextMsg := providers.Message{
		Role:    providers.RoleSystem,
		Content: "The following context was retrieved from relevant documents. Use it to inform your response:\n\n" + strings.Join(contextParts, "\n\n"),
	}

	return []providers.Message{contextMsg}, nil
}
