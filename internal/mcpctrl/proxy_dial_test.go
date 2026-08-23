package mcpctrl

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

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
