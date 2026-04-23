package chat

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	providerPkg "github.com/redhat/chatplatform/internal/platform/provider"
)

// RAGIngester defines the interface for RAG document ingestion
type RAGIngester interface {
	IngestDocument(ctx context.Context, documentID, filename string, content []byte, mimeType string) (int32, error)
}

// RAGRetriever defines the interface for RAG chunk retrieval
type RAGRetriever interface {
	Retrieve(ctx context.Context, query string, limit int32, workspaceID string, focusedDocIDs []string) ([]providerPkg.RetrievedChunk, error)
}

// IngestAttachmentToRAG sends an attachment to the RAG sidecar for chunking and embedding
// Returns the document ID and chunk count, or empty string and 0 if client is nil
func IngestAttachmentToRAG(ctx context.Context, ragClient RAGIngester, attachmentID uuid.UUID, filename string, content []byte, mimeType string) (string, int32, error) {
	if ragClient == nil {
		return "", 0, nil
	}

	// Use attachment ID as document ID with "attachment:" prefix to namespace it
	docID := "attachment:" + attachmentID.String()

	chunkCount, err := ragClient.IngestDocument(ctx, docID, filename, content, mimeType)
	if err != nil {
		return "", 0, fmt.Errorf("RAG ingest: %w", err)
	}

	return docID, chunkCount, nil
}

// RetrieveAttachmentChunks retrieves relevant chunks from attachment-sourced documents.
// Uses server-side document_ids filtering to ensure target attachment chunks are found
// even when unrelated workspace documents score higher globally.
func RetrieveAttachmentChunks(ctx context.Context, ragClient RAGRetriever, query string, attachmentIDs []uuid.UUID) ([]providerPkg.RetrievedChunk, error) {
	if ragClient == nil || len(attachmentIDs) == 0 {
		return nil, nil
	}

	// Build document IDs for server-side filtering
	docIDs := make([]string, len(attachmentIDs))
	for i, attID := range attachmentIDs {
		docIDs[i] = "attachment:" + attID.String()
	}

	// Retrieve with server-side document_ids filter — sidecar applies IN clause
	// before the LIMIT, so target attachment chunks are never crowded out
	chunks, err := ragClient.Retrieve(ctx, query, 5, "", docIDs)
	if err != nil {
		return nil, fmt.Errorf("RAG retrieve attachment chunks: %w", err)
	}

	return chunks, nil
}
