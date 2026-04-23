package runtime

import "github.com/redhat/chatplatform/internal/platform/config"

// HealthReport represents runtime health and configuration
type HealthReport struct {
	Mode         string
	Providers    ProvidersReport
	Capabilities Capabilities
}

// ProvidersReport shows active provider selections
type ProvidersReport struct {
	Auth    string `json:"auth"`
	Authz   string `json:"authz"`
	Session string `json:"session"`
	DB      string `json:"db"`
	RAG     string `json:"rag"`
}

// NewHealthReport creates a health report from mode and providers
func NewHealthReport(mode string, providers config.ProvidersConfig) HealthReport {
	return HealthReport{
		Mode: mode,
		Providers: ProvidersReport{
			Auth:    providers.Auth,
			Authz:   providers.Authz,
			Session: providers.Session,
			DB:      providers.DB,
			RAG:     providers.RAG,
		},
		Capabilities: GetCapabilities(mode),
	}
}
