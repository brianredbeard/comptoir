package chat

import (
	"context"
	"fmt"
	"strings"

	"github.com/redhat/chatplatform/pkg/models"
)

// LimitGetter retrieves the context token limit for a model
type LimitGetter interface {
	GetModelLimit(ctx context.Context, providerName, modelID string) (int, error)
}

// ContextLimitError is returned when message history exceeds the model's context window
type ContextLimitError struct {
	Model string
	Limit int
	Used  int
}

func (e *ContextLimitError) Error() string {
	return fmt.Sprintf("Context window exceeded (%d token limit for %s, %d tokens used)", e.Limit, e.Model, e.Used)
}

// ParseModelID splits "provider_name/model_id" into its parts.
// Returns empty provider if no slash is present.
func ParseModelID(modelID string) (provider, model string) {
	if idx := strings.Index(modelID, "/"); idx >= 0 {
		return modelID[:idx], modelID[idx+1:]
	}
	return "", modelID
}

// CheckContextLimit validates that the message history is within the model's context window.
// Returns a ContextLimitError if exceeded, nil if within limits.
func CheckContextLimit(ctx context.Context, getter LimitGetter, fullModelID string, messages []*models.Message) error {
	providerName, modelID := ParseModelID(fullModelID)
	if providerName == "" {
		// No provider prefix — can't look up limit, allow through
		return nil
	}

	limit, err := getter.GetModelLimit(ctx, providerName, modelID)
	if err != nil {
		// Limit lookup failed — allow through rather than blocking
		return nil
	}

	// Sum token counts from all messages
	var totalTokens int
	for _, msg := range messages {
		if msg.TokenCount != nil {
			totalTokens += *msg.TokenCount
		}
	}

	if totalTokens > limit {
		return &ContextLimitError{
			Model: modelID,
			Limit: limit,
			Used:  totalTokens,
		}
	}

	return nil
}
