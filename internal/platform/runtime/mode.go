package runtime

// Runtime modes
const (
	// ModeDev is a local-development mode that permits insecure defaults
	// (dev credentials, plaintext transport). It must never be used in
	// production; standard/scaled fail closed on those defaults.
	ModeDev      = "dev"
	ModeStandard = "standard"
	ModeScaled   = "scaled"
)

// IsValidMode checks if a mode string is valid
func IsValidMode(mode string) bool {
	switch mode {
	case ModeDev, ModeStandard, ModeScaled:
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
