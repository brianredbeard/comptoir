package aigateway

import (
	"context"
	"errors"
	"testing"

	"github.com/mozilla-ai/any-llm-go/providers"
)

type mockProviderGetterForFactory struct {
	provider providers.Provider
	err      error
}

func (m *mockProviderGetterForFactory) GetProvider(_ context.Context, _ string) (providers.Provider, error) {
	return m.provider, m.err
}

func TestRegistryExecutorFactory_CreateExecutor(t *testing.T) {
	mp := &mockProvider{name: "openai"}
	factory := NewRegistryExecutorFactory(&mockProviderGetterForFactory{provider: mp})

	executor, err := factory.CreateExecutor(context.Background(), "openai")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if executor == nil {
		t.Fatal("expected non-nil executor")
	}

	// Verify executor delegates to provider
	resp, err := executor.Completion(context.Background(), providers.CompletionParams{})
	if err != nil {
		t.Fatalf("unexpected completion error: %v", err)
	}
	if resp.ID != "test" {
		t.Errorf("expected completion ID test, got %q", resp.ID)
	}
}

func TestRegistryExecutorFactory_GetProviderError(t *testing.T) {
	getErr := errors.New("credentials expired")
	factory := NewRegistryExecutorFactory(&mockProviderGetterForFactory{err: getErr})

	_, err := factory.CreateExecutor(context.Background(), "openai")
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, getErr) {
		t.Errorf("expected credentials error, got %v", err)
	}
}
