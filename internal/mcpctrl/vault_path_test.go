package mcpctrl

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateMCPVaultPath(t *testing.T) {
	valid := "secret/data/chatplatform/mcp/team-a"
	assert.NoError(t, ValidateMCPVaultPath(nil))
	assert.NoError(t, ValidateMCPVaultPath(&valid))

	bad := "secret/data/chatplatform/providers/openai"
	assert.Error(t, ValidateMCPVaultPath(&bad))
	bad = "secret/data/chatplatform/mcp/../providers/openai"
	assert.Error(t, ValidateMCPVaultPath(&bad))
	bad = "secret/data/gateway-keys/abc"
	assert.Error(t, ValidateMCPVaultPath(&bad))
}
