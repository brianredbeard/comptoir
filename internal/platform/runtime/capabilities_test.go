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

	t.Run("SCALED and unknown modes are identical to STANDARD", func(t *testing.T) {
		std := GetCapabilities(ModeStandard)
		assert.Equal(t, std, GetCapabilities(ModeScaled))
		assert.Equal(t, std, GetCapabilities("bogus"))
		assert.Equal(t, std, GetCapabilities(""))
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
		assert.False(t, standardCaps.HasCapability(""))
	})

	// allNames is the full set of recognized capability names, each mapped to
	// the struct field it reports on. Exercises every branch of the switch.
	allNames := []string{
		"conversations", "prompts", "workspace", "sharing", "pats", "settings",
		"collaboration", "admin", "documents", "rag", "mcp_governance",
		"usage_analytics", "moderation",
	}

	t.Run("STANDARD reports true for every known name", func(t *testing.T) {
		for _, name := range allNames {
			assert.Truef(t, standardCaps.HasCapability(name), "expected %q enabled in STANDARD", name)
		}
	})

	t.Run("zero-value Capabilities reports false for every known name", func(t *testing.T) {
		var empty Capabilities
		for _, name := range allNames {
			assert.Falsef(t, empty.HasCapability(name), "expected %q disabled on zero-value", name)
		}
	})

	t.Run("reports each field independently", func(t *testing.T) {
		// Toggle a single field and confirm only its name flips, verifying the
		// switch maps each name to the correct struct field.
		cases := map[string]Capabilities{
			"conversations":   {Conversations: true},
			"prompts":         {Prompts: true},
			"workspace":       {Workspace: true},
			"sharing":         {Sharing: true},
			"pats":            {PATs: true},
			"settings":        {Settings: true},
			"collaboration":   {Collaboration: true},
			"admin":           {Admin: true},
			"documents":       {Documents: true},
			"rag":             {RAG: true},
			"mcp_governance":  {MCPGovernance: true},
			"usage_analytics": {UsageAnalytics: true},
			"moderation":      {Moderation: true},
		}
		for name, caps := range cases {
			assert.Truef(t, caps.HasCapability(name), "expected %q true when its field set", name)
			for _, other := range allNames {
				if other == name {
					continue
				}
				assert.Falsef(t, caps.HasCapability(other), "expected %q false when only %q set", other, name)
			}
		}
	})
}
