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

// RetrieveAttachmentChunks retrieves relevant chunks from attachment-sourced documents
// Filters by matching the document ID prefix "attachment:<id>"
func RetrieveAttachmentChunks(ctx context.Context, ragClient *providerPkg.RAGClient, query string, attachmentIDs []uuid.UUID) ([]providerPkg.RetrievedChunk, error) {
	if ragClient == nil || len(attachmentIDs) == 0 {
		return nil, nil
	}

	// Retrieve all chunks, then filter by attachment document IDs
	chunks, err := ragClient.Retrieve(ctx, query, 20, "", nil)
	if err != nil {
		return nil, fmt.Errorf("RAG retrieve attachment chunks: %w", err)
	}

	// Build attachment document ID set
	validDocIDs := make(map[string]bool)
	for _, attID := range attachmentIDs {
		validDocIDs["attachment:"+attID.String()] = true
	}

	// Filter chunks to only those from the specified attachments
	var filtered []providerPkg.RetrievedChunk
	for _, chunk := range chunks {
		if validDocIDs[chunk.DocumentID] {
			filtered = append(filtered, chunk)
		}
	}

	// Limit to top 5
	if len(filtered) > 5 {
		filtered = filtered[:5]
	}

	return filtered, nil
}
