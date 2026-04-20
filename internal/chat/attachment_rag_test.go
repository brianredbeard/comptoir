package chat

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

func TestIngestAttachmentToRAG(t *testing.T) {
	t.Run("ingests large file to RAG sidecar", func(t *testing.T) {
		// Mock RAG client
		mockClient := &mockRAGClient{}

		attID := uuid.New()
		filename := "large-doc.txt"
		content := make([]byte, 60000) // 60KB
		copy(content, []byte("This is a large document"))
		mimeType := "text/plain"

		docID, chunkCount, err := IngestAttachmentToRAG(context.Background(), mockClient, attID, filename, content, mimeType)
		assert.NoError(t, err)
		assert.NotEmpty(t, docID)
		assert.Greater(t, chunkCount, int32(0))
		assert.True(t, mockClient.ingested)
	})

	t.Run("returns empty when client is nil", func(t *testing.T) {
		docID, chunkCount, err := IngestAttachmentToRAG(context.Background(), nil, uuid.New(), "file.txt", []byte("content"), "text/plain")
		assert.NoError(t, err)
		assert.Empty(t, docID)
		assert.Zero(t, chunkCount)
	})
}

// Mock RAG client for testing
type mockRAGClient struct {
	ingested bool
}

func (m *mockRAGClient) IngestDocument(ctx context.Context, documentID, filename string, content []byte, mimeType string) (int32, error) {
	m.ingested = true
	return 5, nil // Return 5 chunks
}

func (m *mockRAGClient) Retrieve(ctx context.Context, query string, limit int32, workspaceID string) ([]interface{}, error) {
	return nil, nil
}
