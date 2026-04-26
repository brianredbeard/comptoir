package runtime

// Runtime modes
const (
	ModeStandard = "standard"
	ModeScaled   = "scaled"
)

// IsValidMode checks if a mode string is valid
func IsValidMode(mode string) bool {
	switch mode {
	case ModeStandard, ModeScaled:
		return true
	default:
		return false
	}
}

// Provider identifiers
const (
	// Auth providers
	AuthProviderOIDC = "oidc"

	// Authz providers
	AuthzProviderSpiceDB = "spicedb"

	// Session providers
	SessionProviderPostgres = "postgres"

	// DB providers
	DBProviderPostgres = "postgres"

	// RAG providers
	RAGProviderDisabled = "disabled"
	RAGProviderSidecar  = "sidecar"
)
