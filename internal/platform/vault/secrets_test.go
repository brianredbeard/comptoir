package vault

import (
	"fmt"
	"testing"
)

type fakeSecretReader struct {
	data map[string]interface{}
	err  error
}

func (f fakeSecretReader) GetSecret(path string) (map[string]interface{}, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.data, nil
}

// TM-008: secret resolution prefers Vault and falls back to the env var.
func TestResolveSecret(t *testing.T) {
	const envVar = "TEST_RESOLVE_SECRET"

	t.Run("vault value wins", func(t *testing.T) {
		t.Setenv(envVar, "from-env")
		reader := fakeSecretReader{data: map[string]interface{}{"value": "from-vault"}}
		got, src := ResolveSecret(reader, "secret/data/x", "value", envVar)
		if got != "from-vault" || src != "vault" {
			t.Fatalf("got (%q,%q), want (from-vault,vault)", got, src)
		}
	})

	t.Run("env fallback when reader nil", func(t *testing.T) {
		t.Setenv(envVar, "from-env")
		got, src := ResolveSecret(nil, "secret/data/x", "value", envVar)
		if got != "from-env" || src != "env" {
			t.Fatalf("got (%q,%q), want (from-env,env)", got, src)
		}
	})

	t.Run("env fallback when vault read errors", func(t *testing.T) {
		t.Setenv(envVar, "from-env")
		reader := fakeSecretReader{err: fmt.Errorf("no data")}
		got, src := ResolveSecret(reader, "secret/data/x", "value", envVar)
		if got != "from-env" || src != "env" {
			t.Fatalf("got (%q,%q), want (from-env,env)", got, src)
		}
	})

	t.Run("env fallback when field missing", func(t *testing.T) {
		t.Setenv(envVar, "from-env")
		reader := fakeSecretReader{data: map[string]interface{}{"other": "x"}}
		got, src := ResolveSecret(reader, "secret/data/x", "value", envVar)
		if got != "from-env" || src != "env" {
			t.Fatalf("got (%q,%q), want (from-env,env)", got, src)
		}
	})

	t.Run("empty when neither set", func(t *testing.T) {
		got, src := ResolveSecret(nil, "", "value", envVar)
		if got != "" || src != "" {
			t.Fatalf("got (%q,%q), want empty", got, src)
		}
	})
}
