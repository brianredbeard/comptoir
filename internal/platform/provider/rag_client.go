package provider

import (
	"context"
	"fmt"
	"time"

	ragpb "github.com/redhat/chatplatform/internal/platform/provider/gen/chatplatform/rag/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// RAGClient wraps the gRPC RAGService client
type RAGClient struct {
	conn   *grpc.ClientConn
	client ragpb.RAGServiceClient
}

// NewRAGClient creates a new RAG gRPC client with its own connection
func NewRAGClient(addr string) (*RAGClient, error) {
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to RAG sidecar at %s: %w", addr, err)
	}

	return &RAGClient{
		conn:   conn,
		client: ragpb.NewRAGServiceClient(conn),
	}, nil
}

// Close closes the gRPC connection
func (r *RAGClient) Close() error {
	if r.conn != nil {
		return r.conn.Close()
	}
	return nil
}

// IsHealthy returns true if the RAG sidecar's gRPC health service reports SERVING
func (r *RAGClient) IsHealthy() bool {
	if r.conn == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	healthClient := healthpb.NewHealthClient(r.conn)
	resp, err := healthClient.Check(ctx, &healthpb.HealthCheckRequest{
		Service: "chatplatform.rag.v1.RAGService",
	})
	if err != nil {
		return false
	}
	return resp.Status == healthpb.HealthCheckResponse_SERVING
}

// IngestDocument sends a document for ingestion (chunk, embed, store)
func (r *RAGClient) IngestDocument(ctx context.Context, documentID, filename string, content []byte, mimeType string) (int32, error) {
	resp, err := r.client.IngestDocument(ctx, &ragpb.IngestDocumentRequest{
		DocumentId: documentID,
		Filename:   filename,
		Content:    content,
		MimeType:   mimeType,
	})
	if err != nil {
		return 0, fmt.Errorf("ingest document: %w", err)
	}
	return resp.ChunkCount, nil
}

// RetrievedChunk represents a chunk returned from retrieval
type RetrievedChunk struct {
	DocumentID string
	ChunkIndex int32
	Content    string
	Score      float32
	Filename   string
}

// Retrieve finds relevant chunks for a query.
// If focusedDocIDs is non-empty, results are filtered to only those documents.
func (r *RAGClient) Retrieve(ctx context.Context, query string, limit int32, workspaceID string, focusedDocIDs []string) ([]RetrievedChunk, error) {
	req := &ragpb.RetrieveRequest{
		Query: query,
		Limit: limit,
	}
	if workspaceID != "" {
		req.WorkspaceId = &workspaceID
	}

	resp, err := r.client.Retrieve(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("retrieve: %w", err)
	}

	// Build focused doc set for filtering
	focusedSet := make(map[string]bool, len(focusedDocIDs))
	for _, id := range focusedDocIDs {
		focusedSet[id] = true
	}

	chunks := make([]RetrievedChunk, 0, len(resp.Chunks))
	for _, c := range resp.Chunks {
		if len(focusedSet) > 0 && !focusedSet[c.DocumentId] {
			continue
		}
		chunks = append(chunks, RetrievedChunk{
			DocumentID: c.DocumentId,
			ChunkIndex: c.ChunkIndex,
			Content:    c.Content,
			Score:      c.Score,
			Filename:   c.Filename,
		})
	}
	return chunks, nil
}
