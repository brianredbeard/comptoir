package runtime

import (
	"testing"

	"github.com/mozilla-ai/any-llm-go/providers"
)

func TestEnsureUsageStreamOptions_OverridesClientOptOut(t *testing.T) {
	p := ensureUsageStreamOptions(providers.CompletionParams{
		StreamOptions: &providers.StreamOptions{IncludeUsage: false},
	})
	if p.StreamOptions == nil || !p.StreamOptions.IncludeUsage {
		t.Fatal("client-supplied include_usage=false must be overridden")
	}
}
