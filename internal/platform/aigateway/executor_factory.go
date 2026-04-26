package aigateway

import (
	"context"
	"fmt"

	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/pkg/aigateway/runtime"
)

// ProviderGetter retrieves a provider by name.
// Satisfied by *llm.ProviderRegistry.
type ProviderGetter interface {
	GetProvider(ctx context.Context, name string) (providers.Provider, error)
}

// RegistryExecutorFactory implements router.ExecutorFactory using ProviderRegistry.
type RegistryExecutorFactory struct {
	getter ProviderGetter
}

// NewRegistryExecutorFactory creates an executor factory backed by a provider registry.
func NewRegistryExecutorFactory(getter ProviderGetter) *RegistryExecutorFactory {
	return &RegistryExecutorFactory{getter: getter}
}

// CreateExecutor creates a runtime.Executor for the named provider.
func (f *RegistryExecutorFactory) CreateExecutor(ctx context.Context, providerName string) (runtime.Executor, error) {
	provider, err := f.getter.GetProvider(ctx, providerName)
	if err != nil {
		return nil, fmt.Errorf("get provider %s: %w", providerName, err)
	}
	return &ProviderExecutor{provider: provider}, nil
}
