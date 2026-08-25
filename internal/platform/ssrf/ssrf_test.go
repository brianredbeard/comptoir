package ssrf

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeResolver maps hostnames to fixed IPs so tests can exercise the policy
// without real DNS.
type fakeResolver map[string][]net.IP

func (f fakeResolver) LookupIP(_ context.Context, _, host string) ([]net.IP, error) {
	if ips, ok := f[host]; ok {
		return ips, nil
	}
	// IP literals resolve to themselves.
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: host}
}

func withResolver(t *testing.T, r resolver) {
	t.Helper()
	prev := netResolver
	netResolver = r
	t.Cleanup(func() { netResolver = prev })
}

func TestValidateURL(t *testing.T) {
	withResolver(t, fakeResolver{
		"metadata.example":  {net.ParseIP("169.254.169.254")},
		"internal.example":  {net.ParseIP("10.1.2.3")},
		"localhost.example": {net.ParseIP("127.0.0.1")},
		"public.example":    {net.ParseIP("203.0.113.10")},
	})

	tests := []struct {
		name    string
		url     string
		policy  Policy
		wantErr bool
	}{
		{"cloud metadata always blocked", "http://metadata.example/latest/meta-data/", Policy{AllowPrivate: true, AllowLoopback: true}, true},
		{"private blocked when disallowed", "http://internal.example:8000/v1", Policy{}, true},
		{"private allowed when permitted", "http://internal.example:8000/v1", Policy{AllowPrivate: true}, false},
		{"loopback blocked when disallowed", "http://localhost.example:11434", Policy{AllowPrivate: true}, true},
		{"loopback allowed when permitted", "http://localhost.example:11434", Policy{AllowLoopback: true}, false},
		{"public always allowed", "https://public.example/v1", Policy{}, false},
		{"allowlisted host bypasses ip check", "http://internal.example:8000", Policy{AllowedHosts: []string{"internal.example"}}, false},
		{"bad scheme rejected", "file:///etc/passwd", Policy{AllowPrivate: true}, true},
		{"no host rejected", "http:///v1", Policy{AllowPrivate: true}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateURL(tc.url, tc.policy)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidateURL(%q) err=%v, wantErr=%v", tc.url, err, tc.wantErr)
			}
		})
	}
}

// TestSafeDialContext_BlocksAtDial proves the policy is enforced at connect
// time (the DNS-rebinding defense), not just pre-flight.
func TestSafeDialContext_BlocksAtDial(t *testing.T) {
	dial := safeDialContext(Policy{AllowPrivate: true}) // loopback + metadata still blocked

	if _, err := dial(context.Background(), "tcp", "169.254.169.254:80"); err == nil {
		t.Fatal("expected metadata dial to be blocked")
	} else if !strings.Contains(err.Error(), "SSRF blocked") {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := dial(context.Background(), "tcp", "127.0.0.1:80"); err == nil {
		t.Fatal("expected loopback dial to be blocked when AllowLoopback=false")
	}
}

// TestSafeHTTPClient_PolicyEndToEnd exercises the real dialer against a
// loopback test server under both policies.
func TestSafeHTTPClient_PolicyEndToEnd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// Loopback allowed → request succeeds.
	okClient := SafeHTTPClient(5*time.Second, Policy{AllowLoopback: true})
	resp, err := okClient.Get(srv.URL)
	if err != nil {
		t.Fatalf("expected success with AllowLoopback, got %v", err)
	}
	resp.Body.Close()

	// Loopback blocked → dial fails.
	blockClient := SafeHTTPClient(5*time.Second, Policy{})
	if _, err := blockClient.Get(srv.URL); err == nil {
		t.Fatal("expected loopback request to be blocked by default policy")
	}
}
