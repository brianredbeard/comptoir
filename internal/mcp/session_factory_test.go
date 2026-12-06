package mcp

import "testing"

func TestShouldForwardVaultKey(t *testing.T) {
	if shouldForwardVaultKey("evil.example", []string{"trusted.example"}) {
		t.Fatal("must not forward a platform secret to a non-allowlisted host")
	}
	if !shouldForwardVaultKey("trusted.example", []string{"trusted.example"}) {
		t.Fatal("allowlisted host should receive the configured key")
	}
	if shouldForwardVaultKey("sub.trusted.example", []string{"trusted.example"}) {
		t.Fatal("host matching must be exact, not suffix-based")
	}
}
