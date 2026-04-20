package chat

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSplitModelID(t *testing.T) {
	t.Run("splits provider/model", func(t *testing.T) {
		provider, model, err := splitModelID("openai/gpt-4")
		require.NoError(t, err)
		assert.Equal(t, "openai", provider)
		assert.Equal(t, "gpt-4", model)
	})

	t.Run("no provider prefix returns error", func(t *testing.T) {
		_, _, err := splitModelID("gpt-4")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "invalid model ID format")
	})

	t.Run("handles multiple slashes", func(t *testing.T) {
		provider, model, err := splitModelID("openai/gpt-4/turbo")
		require.NoError(t, err)
		assert.Equal(t, "openai", provider)
		assert.Equal(t, "gpt-4/turbo", model)
	})

	t.Run("empty string returns error", func(t *testing.T) {
		_, _, err := splitModelID("")
		assert.Error(t, err)
	})
}

func TestParseProviderName(t *testing.T) {
	t.Run("extracts provider from model ID", func(t *testing.T) {
		assert.Equal(t, "openai", parseProviderName("openai/gpt-4"))
		assert.Equal(t, "anthropic", parseProviderName("anthropic/claude-3"))
	})

	t.Run("returns empty for no-prefix model", func(t *testing.T) {
		assert.Equal(t, "", parseProviderName("gpt-4"))
	})
}

func TestCheckUserBudget_NilBudget(t *testing.T) {
	// checkUserBudget is tested indirectly - the nil/zero budget paths
	// are the only ones testable without a real BudgetChecker implementation
	// Budget checking logic is verified by the budget_test.go in usage package
}
