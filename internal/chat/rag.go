package chat

import (
	"context"
	"fmt"
	"strings"

	"github.com/redhat/chatplatform/internal/platform/provider"
	pb "github.com/redhat/chatplatform/internal/platform/provider/gen/chatplatform/provider/v1"
)

// BuildRAGContext retrieves relevant document chunks and formats them as context messages
func BuildRAGContext(ctx context.Context, ragClient *provider.RAGClient, query string, workspaceID string) ([]*pb.Message, error) {
	if ragClient == nil || workspaceID == "" {
		return nil, nil
	}

	chunks, err := ragClient.Retrieve(ctx, query, 5, workspaceID)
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

	contextMsg := &pb.Message{
		Role:    "system",
		Content: "The following context was retrieved from relevant documents. Use it to inform your response:\n\n" + strings.Join(contextParts, "\n\n"),
	}

	return []*pb.Message{contextMsg}, nil
}
