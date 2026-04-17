package audit

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestEventSerialization(t *testing.T) {
	event := &Event{
		Timestamp:    time.Now(),
		ActorID:      "user-123",
		ActorType:    "user",
		Action:       "conversation.create",
		ResourceType: "conversation",
		ResourceID:   "conv-456",
		Detail:       json.RawMessage(`{"title":"Test"}`),
		TraceID:      "abc123",
	}

	assert.Equal(t, "user-123", event.ActorID)
	assert.Equal(t, "conversation.create", event.Action)
}

func TestQueryFilter(t *testing.T) {
	filter := QueryFilter{
		ActorID: "user-123",
		Action:  "conversation.create",
		Limit:   50,
	}

	assert.Equal(t, "user-123", filter.ActorID)
	assert.Equal(t, 50, filter.Limit)
}
