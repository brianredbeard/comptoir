package provider

import (
	"context"
	"fmt"

	ragpb "github.com/redhat/chatplatform/internal/platform/provider/gen/chatplatform/rag/v1"
)

// RAGClient wraps the gRPC RAGService client
type RAGClient struct {
	client ragpb.RAGServiceClient
}

// NewRAGClient creates a RAG client from an existing gRPC connection
func (c *Client) RAG() *RAGClient {
	return &RAGClient{
		client: ragpb.NewRAGServiceClient(c.conn),
	}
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

// Retrieve finds relevant chunks for a query
func (r *RAGClient) Retrieve(ctx context.Context, query string, limit int32, workspaceID string) ([]RetrievedChunk, error) {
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

	chunks := make([]RetrievedChunk, 0, len(resp.Chunks))
	for _, c := range resp.Chunks {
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
