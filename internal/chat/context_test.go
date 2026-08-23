package chat

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/redhat/chatplatform/pkg/models"
)

func TestContextLimitError_Error(t *testing.T) {
	err := &ContextLimitError{Model: "gpt-4", Limit: 8000, Used: 9001}
	msg := err.Error()
	assert.Contains(t, msg, "8000")
	assert.Contains(t, msg, "gpt-4")
	assert.Contains(t, msg, "9001")
	assert.Contains(t, msg, "Context window exceeded")
}

type mockLimitGetter struct {
	limit int
	err   error
}

func (m *mockLimitGetter) GetModelLimit(ctx context.Context, providerName, modelID string) (int, error) {
	return m.limit, m.err
}

func TestCheckContextLimit_UnderLimit(t *testing.T) {
	getter := &mockLimitGetter{limit: 32768}
	tokens := 100
	msgs := []*models.Message{
		{Role: "user", Content: "hello", TokenCount: &tokens},
		{Role: "assistant", Content: "hi", TokenCount: &tokens},
	}

	err := CheckContextLimit(context.Background(), getter, "openai/gpt-4o", msgs)
	assert.NoError(t, err)
}

func TestCheckContextLimit_OverLimit(t *testing.T) {
	getter := &mockLimitGetter{limit: 100}
	tokens := 80
	msgs := []*models.Message{
		{Role: "user", Content: "hello", TokenCount: &tokens},
		{Role: "assistant", Content: "hi", TokenCount: &tokens},
	}

	err := CheckContextLimit(context.Background(), getter, "openai/gpt-4o", msgs)
	assert.Error(t, err)

	var limitErr *ContextLimitError
	assert.ErrorAs(t, err, &limitErr)
	assert.Equal(t, 100, limitErr.Limit)
	assert.Equal(t, 160, limitErr.Used)
	assert.Equal(t, "gpt-4o", limitErr.Model)
}

func TestCheckContextLimit_NoTokenCounts(t *testing.T) {
	getter := &mockLimitGetter{limit: 32768}
	msgs := []*models.Message{
		{Role: "user", Content: "hello"},
		{Role: "assistant", Content: "hi"},
	}

	// Messages without token counts should not trigger limit
	err := CheckContextLimit(context.Background(), getter, "openai/gpt-4o", msgs)
	assert.NoError(t, err)
}

func TestCheckContextLimit_NoProviderPrefix(t *testing.T) {
	getter := &mockLimitGetter{limit: 100, err: fmt.Errorf("not found")}
	msgs := []*models.Message{}

	// Model without provider prefix — limit lookup fails, should pass through
	err := CheckContextLimit(context.Background(), getter, "gpt-4o", msgs)
	assert.NoError(t, err)
}

func TestParseModelID(t *testing.T) {
	tests := []struct {
		input    string
		provider string
		model    string
	}{
		{"openai/gpt-4o", "openai", "gpt-4o"},
		{"Production Inference/granite-3b", "Production Inference", "granite-3b"},
		{"gpt-4o", "", "gpt-4o"},
	}

	for _, tt := range tests {
		p, m := ParseModelID(tt.input)
		assert.Equal(t, tt.provider, p, "provider for %q", tt.input)
		assert.Equal(t, tt.model, m, "model for %q", tt.input)
	}
}
