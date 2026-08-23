package chat

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildRAGContext_NoOp(t *testing.T) {
	t.Run("nil client returns no context", func(t *testing.T) {
		msgs, err := BuildRAGContext(context.Background(), nil, "query", "workspace-1", nil)
		require.NoError(t, err)
		assert.Nil(t, msgs)
	})

	t.Run("empty workspace returns no context", func(t *testing.T) {
		// A non-nil client is unnecessary: an empty workspace short-circuits before
		// any client call, so passing nil is safe and still exercises the guard.
		msgs, err := BuildRAGContext(context.Background(), nil, "query", "", nil)
		require.NoError(t, err)
		assert.Nil(t, msgs)
	})
}
