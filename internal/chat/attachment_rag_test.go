package chat

import (
	"context"
	"testing"

	"github.com/google/uuid"
	providerPkg "github.com/redhat/chatplatform/internal/platform/provider"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockRAGIngester implements RAGIngester for testing
type mockRAGIngester struct {
	ingested bool
}

func (m *mockRAGIngester) IngestDocument(ctx context.Context, documentID, filename string, content []byte, mimeType string) (int32, error) {
	m.ingested = true
	return 5, nil
}

// mockRAGRetriever implements RAGRetriever for testing
type mockRAGRetriever struct {
	lastQuery     string
	lastLimit     int32
	lastWorkspace string
	lastDocIDs    []string
	returnChunks  []providerPkg.RetrievedChunk
	returnErr     error
}

func (m *mockRAGRetriever) Retrieve(ctx context.Context, query string, limit int32, workspaceID string, focusedDocIDs []string) ([]providerPkg.RetrievedChunk, error) {
	m.lastQuery = query
	m.lastLimit = limit
	m.lastWorkspace = workspaceID
	m.lastDocIDs = focusedDocIDs
	return m.returnChunks, m.returnErr
}

func TestIngestAttachmentToRAG(t *testing.T) {
	t.Run("ingests and returns document ID with attachment prefix", func(t *testing.T) {
		mock := &mockRAGIngester{}
		attID := uuid.New()

		docID, chunkCount, err := IngestAttachmentToRAG(context.Background(), mock, attID, "file.txt", []byte("content"), "text/plain")
		require.NoError(t, err)
		assert.Equal(t, "attachment:"+attID.String(), docID)
		assert.Equal(t, int32(5), chunkCount)
		assert.True(t, mock.ingested)
	})

	t.Run("returns empty when client is nil", func(t *testing.T) {
		docID, chunkCount, err := IngestAttachmentToRAG(context.Background(), nil, uuid.New(), "file.txt", []byte("content"), "text/plain")
		assert.NoError(t, err)
		assert.Empty(t, docID)
		assert.Zero(t, chunkCount)
	})
}

func TestRetrieveAttachmentChunks_PassesDocIDsToServer(t *testing.T) {
	attID1 := uuid.MustParse("550e8400-e29b-41d4-a716-446655440000")
	attID2 := uuid.MustParse("660e8400-e29b-41d4-a716-446655440000")

	mock := &mockRAGRetriever{
		returnChunks: []providerPkg.RetrievedChunk{
			{DocumentID: "attachment:" + attID1.String(), Content: "chunk1", Score: 0.9},
			{DocumentID: "attachment:" + attID2.String(), Content: "chunk2", Score: 0.8},
		},
	}

	chunks, err := RetrieveAttachmentChunks(context.Background(), mock, "test query", []uuid.UUID{attID1, attID2})
	require.NoError(t, err)
	assert.Len(t, chunks, 2)

	// Verify document IDs were passed for server-side filtering (the key fix)
	assert.Equal(t, []string{
		"attachment:" + attID1.String(),
		"attachment:" + attID2.String(),
	}, mock.lastDocIDs)

	// Verify limit is 5 (not 20 — we no longer over-fetch and post-filter)
	assert.Equal(t, int32(5), mock.lastLimit)

	// Verify no workspace filter
	assert.Empty(t, mock.lastWorkspace)
}

func TestRetrieveAttachmentChunks_NilClient(t *testing.T) {
	chunks, err := RetrieveAttachmentChunks(context.Background(), nil, "query", []uuid.UUID{uuid.New()})
	assert.NoError(t, err)
	assert.Nil(t, chunks)
}

func TestRetrieveAttachmentChunks_EmptyAttachments(t *testing.T) {
	mock := &mockRAGRetriever{}
	chunks, err := RetrieveAttachmentChunks(context.Background(), mock, "query", nil)
	assert.NoError(t, err)
	assert.Nil(t, chunks)
}
