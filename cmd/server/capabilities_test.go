package main

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/redhat/chatplatform/internal/platform/config"
	"github.com/redhat/chatplatform/internal/platform/runtime"
)

func TestCapabilityGating(t *testing.T) {
	t.Run("STANDARD mode has all capabilities", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_MODE", "standard")
		defer os.Unsetenv("CHATPLATFORM_MODE")

		cfg, err := config.Load()
		assert.NoError(t, err)

		caps := runtime.GetCapabilities(cfg.Mode)

		// All features available
		assert.True(t, caps.Conversations)
		assert.True(t, caps.Collaboration)
		assert.True(t, caps.Admin)
		assert.True(t, caps.Documents)
		assert.True(t, caps.MCPGovernance)
	})
}
