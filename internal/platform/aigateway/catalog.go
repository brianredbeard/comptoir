package aigateway

import (
	"context"

	"github.com/redhat/chatplatform/internal/chat"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// CatalogAdapter implements runtime.Catalog by wrapping a chat.ModelLister.
type CatalogAdapter struct {
	lister chat.ModelLister
}

// NewCatalogAdapter creates a catalog adapter.
func NewCatalogAdapter(lister chat.ModelLister) *CatalogAdapter {
	return &CatalogAdapter{lister: lister}
}

// ListModels returns the list of enabled models.
func (c *CatalogAdapter) ListModels(ctx context.Context) ([]core.ModelInfo, error) {
	enabled, err := c.lister.ListEnabledModels(ctx)
	if err != nil {
		return nil, err
	}

	models := make([]core.ModelInfo, 0, len(enabled))
	for _, m := range enabled {
		models = append(models, core.ModelInfo{
			ID:       m.ID,
			Name:     m.Name,
			Provider: m.Provider,
		})
	}
	return models, nil
}
