package runtime

// Capabilities defines what features are available in a deployment mode
type Capabilities struct {
	// Core features (all modes)
	Conversations bool
	Prompts       bool
	Workspace     bool
	Sharing       bool
	PATs          bool
	Settings      bool

	// STANDARD/SCALED only
	Collaboration  bool
	Admin          bool
	Documents      bool
	RAG            bool
	MCPGovernance  bool
	UsageAnalytics bool
	Moderation     bool
}

// GetCapabilities returns the capability set for a given mode
func GetCapabilities(mode string) Capabilities {
	switch mode {
	case ModeLocal:
		return Capabilities{
			Conversations: true,
			Prompts:       true,
			Workspace:     true,
			Sharing:       true,
			PATs:          true,
			Settings:      true,
			Admin:         true, // Provider configuration available in LOCAL
			// Collaboration, Documents, RAG, MCPGovernance, UsageAnalytics, Moderation remain false
		}
	case ModeStandard, ModeScaled:
		return Capabilities{
			Conversations:  true,
			Prompts:        true,
			Workspace:      true,
			Sharing:        true,
			PATs:           true,
			Settings:       true,
			Collaboration:  true,
			Admin:          true,
			Documents:      true,
			RAG:            true,
			MCPGovernance:  true,
			UsageAnalytics: true,
			Moderation:     true,
		}
	default:
		// Unknown mode defaults to STANDARD capabilities
		return GetCapabilities(ModeStandard)
	}
}

// HasCapability checks if a named capability is enabled
func (c Capabilities) HasCapability(name string) bool {
	switch name {
	case "conversations":
		return c.Conversations
	case "prompts":
		return c.Prompts
	case "workspace":
		return c.Workspace
	case "sharing":
		return c.Sharing
	case "pats":
		return c.PATs
	case "settings":
		return c.Settings
	case "collaboration":
		return c.Collaboration
	case "admin":
		return c.Admin
	case "documents":
		return c.Documents
	case "rag":
		return c.RAG
	case "mcp_governance":
		return c.MCPGovernance
	case "usage_analytics":
		return c.UsageAnalytics
	case "moderation":
		return c.Moderation
	default:
		return false
	}
}
