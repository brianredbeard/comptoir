package mcpctrl

import (
	"fmt"
	"strings"
)

// MCPVaultPathPrefix is the only Vault namespace a client may reference when
// configuring an MCP server. Vault paths are otherwise platform-controlled:
// allowing an arbitrary path lets a workspace integration admin read another
// tenant's or the platform's provider credentials.
const MCPVaultPathPrefix = "secret/data/chatplatform/mcp/"

// ValidateMCPVaultPath rejects a client-supplied Vault path outside the
// dedicated MCP namespace. An empty path is allowed (no Vault credential).
func ValidateMCPVaultPath(path *string) error {
	if path == nil || strings.TrimSpace(*path) == "" {
		return nil
	}
	clean := strings.TrimSpace(*path)
	if !strings.HasPrefix(clean, MCPVaultPathPrefix) || strings.Contains(clean, "..") {
		return fmt.Errorf("vault_path must be under %s", MCPVaultPathPrefix)
	}
	return nil
}
