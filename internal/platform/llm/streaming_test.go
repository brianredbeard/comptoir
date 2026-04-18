package llm

import (
	"context"
	"testing"

	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/stretchr/testify/assert"
)

// TestCompletionStreamChunkFormat verifies any-llm-go chunk structure matches our expectations
func TestCompletionStreamChunkFormat(t *testing.T) {
	// This test uses a mock to verify the chunk format we expect from any-llm-go
	// Real providers tested in integration tests
	mock := &mockStreamingProvider{
		chunks: []providers.ChatCompletionChunk{
			{Choices: []providers.ChunkChoice{{Delta: providers.ChunkDelta{Content: "Hello"}}}},
			{Choices: []providers.ChunkChoice{{Delta: providers.ChunkDelta{Content: " world"}}}},
			{Choices: []providers.ChunkChoice{{Delta: providers.ChunkDelta{Content: ""}}}},
		},
	}

	chunks, errs := mock.CompletionStream(context.Background(), providers.CompletionParams{})

	var collected string
	for chunk := range chunks {
		if len(chunk.Choices) > 0 {
			collected += chunk.Choices[0].Delta.Content
		}
	}

	assert.NoError(t, <-errs)
	assert.Equal(t, "Hello world", collected, "chunks should have Choices[0].Delta.Content field")
}

// mockStreamingProvider returns pre-defined chunks for testing
type mockStreamingProvider struct {
	chunks []providers.ChatCompletionChunk
}

func (m *mockStreamingProvider) Completion(ctx context.Context, params providers.CompletionParams) (*providers.ChatCompletion, error) {
	return nil, nil
}

func (m *mockStreamingProvider) CompletionStream(ctx context.Context, params providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	chunks := make(chan providers.ChatCompletionChunk, len(m.chunks))
	errs := make(chan error, 1)

	go func() {
		defer close(chunks)
		defer close(errs)
		for _, chunk := range m.chunks {
			chunks <- chunk
		}
	}()

	return chunks, errs
}
