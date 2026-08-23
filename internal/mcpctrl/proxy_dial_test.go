package mcpctrl

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

// seqResolver returns a different set of IPs on each successive LookupIP call,
// simulating DNS rebinding (public at validation time, internal at connect time).
type seqResolver struct {
	calls [][]net.IP
	n     int
}

func (s *seqResolver) LookupIP(_ context.Context, _, _ string) ([]net.IP, error) {
	if s.n >= len(s.calls) {
		return s.calls[len(s.calls)-1], nil
	}
	r := s.calls[s.n]
	s.n++
	return r, nil
}

// TestSafeClient_DefeatsDNSRebinding proves the dial-time guard blocks a request
// even when the pre-flight validation passed: the host resolves to a public IP
// at validation (allowed) and to loopback at connect (rebind). Because the dialer
// re-resolves and re-validates at connect time, the connection is refused.
func TestSafeClient_DefeatsDNSRebinding(t *testing.T) {
	// Real loopback server — if the guard failed, the rebind would reach it.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	orig := netResolver
	defer func() { netResolver = orig }()
	netResolver = &seqResolver{calls: [][]net.IP{
		{net.ParseIP("8.8.8.8")},   // call 1: validation sees a public IP → passes
		{net.ParseIP("127.0.0.1")}, // call 2: dial re-resolves to loopback → must be blocked
	}}

	// Pre-flight validation passes (public IP).
	if err := ValidateEndpointURL("http://rebind.test/mcp", nil); err != nil {
		t.Fatalf("pre-flight validation should pass on the public IP, got %v", err)
	}

	// The actual request must be blocked at dial (rebind to loopback).
	client := NewSafeHTTPClient(5*time.Second, nil)
	if resp, err := client.Get("http://rebind.test" + hostPort(t, srv.URL) + "/mcp"); err == nil {
		resp.Body.Close()
		t.Fatal("expected the rebind to loopback to be blocked at dial time")
	}
}

func hostPort(t *testing.T, rawURL string) string {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return ":" + u.Port()
}

// TestNewSafeHTTPClient_BlocksAtDialTime proves the SSRF guard is enforced at
// connection time, not only in a pre-flight check. A pre-flight-only validator
// is bypassable via DNS rebinding (resolve to a public IP during validation,
// loopback/internal at connect); a dial-time check closes that gap.
func TestNewSafeHTTPClient_BlocksAtDialTime(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	host := mustHost(t, srv.URL)

	// No allowlist: the loopback target must be blocked when the client dials.
	blocked := NewSafeHTTPClient(5*time.Second, nil)
	if resp, err := blocked.Get(srv.URL); err == nil {
		resp.Body.Close()
		t.Fatal("expected safe client to block a loopback connection at dial time")
	}

	// Allowlisted host bypasses the private-range block (trusted first-party).
	allowed := NewSafeHTTPClient(5*time.Second, []string{host})
	resp, err := allowed.Get(srv.URL)
	if err != nil {
		t.Fatalf("allowlisted host must be permitted to connect: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from allowlisted host, got %d", resp.StatusCode)
	}
}

func mustHost(t *testing.T, rawURL string) string {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse test server URL: %v", err)
	}
	return u.Hostname()
}
