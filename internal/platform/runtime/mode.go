package runtime

// Runtime modes
const (
	ModeLocal    = "local"
	ModeStandard = "standard"
	ModeScaled   = "scaled"
)

// IsValidMode checks if a mode string is valid
func IsValidMode(mode string) bool {
	switch mode {
	case ModeLocal, ModeStandard, ModeScaled:
		return true
	default:
		return false
	}
}

// Provider identifiers
const (
	// Auth providers
	AuthProviderLocal = "local"
	AuthProviderOIDC  = "oidc"

	// Authz providers
	AuthzProviderLocal   = "local"
	AuthzProviderSpiceDB = "spicedb"

	// Session providers
	SessionProviderMemory   = "memory"
	SessionProviderPostgres = "postgres"

	// DB providers
	DBProviderSQLite   = "sqlite"
	DBProviderPostgres = "postgres"

	// RAG providers
	RAGProviderDisabled = "disabled"
	RAGProviderSidecar  = "sidecar"
)
