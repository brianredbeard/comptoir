package agents

import (
	"net/http"

	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// HandleAgentCardDiscovery serves A2A Agent Cards at /.well-known/agent-card.json
// Query params: ?interface={slug}&workspace_id={uuid} — both required to select a specific card.
// Without params: returns 404 with links to available public interfaces.
func HandleAgentCardDiscovery(store StoreInterface) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		interfaceSlug := r.URL.Query().Get("interface")
		workspaceID := r.URL.Query().Get("workspace_id")

		// Both params required to return an Agent Card
		if interfaceSlug == "" || workspaceID == "" {
			api.WriteError(w, http.StatusNotFound, "INTERFACE_REQUIRED", "query params 'interface' (slug) and 'workspace_id' (UUID) required to fetch an Agent Card")
			return
		}

		// Find the interface by slug + workspace_id among public interfaces
		interfaces, err := store.ListPublicInterfaces(r.Context())
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to retrieve interface")
			return
		}

		var found *models.WorkspaceInterface
		for _, iface := range interfaces {
			if iface.Slug == interfaceSlug && iface.WorkspaceID.String() == workspaceID {
				found = iface
				break
			}
		}

		if found == nil {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "interface not found or not publicly exposed")
			return
		}

		// Build base URL from request
		scheme := "https"
		if r.TLS == nil {
			scheme = "http"
		}
		baseURL := scheme + "://" + r.Host

		card := ProjectAgentCard(found, baseURL)

		w.Header().Set("Content-Type", "application/json")
		api.WriteJSON(w, http.StatusOK, card)
	}
}
