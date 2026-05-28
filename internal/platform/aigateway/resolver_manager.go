package aigateway

import (
	"context"
	"sync/atomic"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/aigateway/catalog"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// ResolverManager provides thread-safe access to a catalog resolver with atomic refresh.
type ResolverManager struct {
	adapter  *CatalogAdapter
	resolver atomic.Pointer[catalog.Resolver]
}

// NewResolverManager creates a resolver manager and loads the initial resolver from the adapter.
func NewResolverManager(ctx context.Context, adapter *CatalogAdapter) (*ResolverManager, error) {
	initial, err := adapter.BuildResolver(ctx)
	if err != nil {
		return nil, err
	}

	mgr := &ResolverManager{adapter: adapter}
	mgr.resolver.Store(initial)
	return mgr, nil
}

// Resolve delegates to the current resolver (atomic read).
// Implements runtime.ModelResolver interface.
func (m *ResolverManager) Resolve(ctx context.Context, input string, workspaceID *uuid.UUID) (*core.ResolvedModel, error) {
	resolver := m.resolver.Load()
	if resolver == nil {
		// Should never happen if NewResolverManager succeeded
		provider, model := core.SplitModelID(input)
		return &core.ResolvedModel{
			RawInput:        input,
			ProviderName:    provider,
			UpstreamModelID: model,
			IsPassthrough:   true,
		}, nil
	}
	return resolver.Resolve(ctx, input, workspaceID)
}

// Refresh rebuilds the resolver from the adapter and atomically swaps it.
// Safe to call concurrently while Resolve is being called.
func (m *ResolverManager) Refresh(ctx context.Context) error {
	newResolver, err := m.adapter.BuildResolver(ctx)
	if err != nil {
		return err
	}
	m.resolver.Store(newResolver)
	return nil
}
