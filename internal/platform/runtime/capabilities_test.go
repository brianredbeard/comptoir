package runtime

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCapabilities(t *testing.T) {
	t.Run("STANDARD mode capabilities", func(t *testing.T) {
		caps := GetCapabilities(ModeStandard)

		// All features supported
		assert.True(t, caps.Conversations)
		assert.True(t, caps.Prompts)
		assert.True(t, caps.Workspace)
		assert.True(t, caps.Sharing)
		assert.True(t, caps.PATs)
		assert.True(t, caps.Settings)
		assert.True(t, caps.Collaboration)
		assert.True(t, caps.Admin)
		assert.True(t, caps.Documents)
		assert.True(t, caps.RAG)
		assert.True(t, caps.MCPGovernance)
		assert.True(t, caps.UsageAnalytics)
		assert.True(t, caps.Moderation)
	})

	t.Run("SCALED mode capabilities", func(t *testing.T) {
		caps := GetCapabilities(ModeScaled)

		// All features supported (same as STANDARD)
		assert.True(t, caps.Conversations)
		assert.True(t, caps.Prompts)
		assert.True(t, caps.Workspace)
		assert.True(t, caps.Sharing)
		assert.True(t, caps.PATs)
		assert.True(t, caps.Settings)
		assert.True(t, caps.Collaboration)
		assert.True(t, caps.Admin)
		assert.True(t, caps.Documents)
		assert.True(t, caps.RAG)
		assert.True(t, caps.MCPGovernance)
		assert.True(t, caps.UsageAnalytics)
		assert.True(t, caps.Moderation)
	})

	t.Run("unknown mode defaults to STANDARD capabilities", func(t *testing.T) {
		caps := GetCapabilities("unknown")

		// Should match STANDARD (all true)
		assert.True(t, caps.Conversations)
		assert.True(t, caps.Collaboration)
		assert.True(t, caps.Admin)
	})
}

func TestHasCapability(t *testing.T) {
	standardCaps := GetCapabilities(ModeStandard)

	t.Run("STANDARD has all capabilities", func(t *testing.T) {
		assert.True(t, standardCaps.HasCapability("conversations"))
		assert.True(t, standardCaps.HasCapability("collaboration"))
		assert.True(t, standardCaps.HasCapability("admin"))
	})

	t.Run("unknown capability returns false", func(t *testing.T) {
		assert.False(t, standardCaps.HasCapability("nonexistent"))
	})
}
