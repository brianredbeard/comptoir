package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseCIDRs(t *testing.T) {
	nets, err := parseCIDRs([]string{"10.0.0.0/8", "192.168.1.5", "  ", "::1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(nets) != 3 {
		t.Fatalf("expected 3 nets, got %d", len(nets))
	}

	if _, err := parseCIDRs([]string{"not-an-ip"}); err == nil {
		t.Fatal("expected error for invalid entry")
	}
	if _, err := parseCIDRs([]string{"10.0.0.0/99"}); err == nil {
		t.Fatal("expected error for invalid CIDR")
	}
}

func TestRealIPFromRequest(t *testing.T) {
	trusted, err := parseCIDRs([]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatalf("parseCIDRs: %v", err)
	}

	newReq := func(remote string, headers map[string]string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = remote
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		return r
	}

	tests := []struct {
		name    string
		trusted bool
		remote  string
		headers map[string]string
		want    string // "" means leave RemoteAddr untouched
	}{
		{
			name:    "trusted peer honors X-Forwarded-For",
			trusted: true,
			remote:  "10.1.2.3:5555",
			headers: map[string]string{"X-Forwarded-For": "203.0.113.9, 10.1.2.3"},
			want:    "203.0.113.9",
		},
		{
			name:    "trusted peer prefers X-Real-IP",
			trusted: true,
			remote:  "10.9.9.9:1111",
			headers: map[string]string{"X-Real-IP": "198.51.100.7", "X-Forwarded-For": "1.2.3.4"},
			want:    "198.51.100.7",
		},
		{
			name:    "untrusted peer ignores headers",
			trusted: true,
			remote:  "203.0.113.50:4444",
			headers: map[string]string{"X-Forwarded-For": "10.0.0.1"},
			want:    "",
		},
		{
			name:    "no trusted proxies configured ignores headers",
			trusted: false,
			remote:  "10.1.2.3:5555",
			headers: map[string]string{"X-Forwarded-For": "203.0.113.9"},
			want:    "",
		},
		{
			name:    "trusted peer with garbage header falls through",
			trusted: true,
			remote:  "10.1.2.3:5555",
			headers: map[string]string{"X-Forwarded-For": "not-an-ip"},
			want:    "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			set := trusted
			if !tc.trusted {
				set = nil
			}
			got := realIPFromRequest(newReq(tc.remote, tc.headers), set)
			if got != tc.want {
				t.Fatalf("realIPFromRequest = %q, want %q", got, tc.want)
			}
		})
	}
}

// TM-012: a client cannot spoof its source IP via X-Forwarded-For when it is not
// behind a trusted proxy.
func TestTrustedRealIP_Middleware(t *testing.T) {
	trusted, _ := parseCIDRs([]string{"10.0.0.0/8"})

	var seen string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.RemoteAddr
	})

	// Untrusted direct peer forging XFF: RemoteAddr must be preserved.
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "203.0.113.7:9999"
	r.Header.Set("X-Forwarded-For", "10.0.0.1")
	trustedRealIP(trusted)(next).ServeHTTP(httptest.NewRecorder(), r)
	if seen != "203.0.113.7:9999" {
		t.Fatalf("untrusted peer must keep RemoteAddr, got %q", seen)
	}

	// Trusted proxy forwarding a real client IP.
	r = httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.0.0.5:9999"
	r.Header.Set("X-Forwarded-For", "198.51.100.22")
	trustedRealIP(trusted)(next).ServeHTTP(httptest.NewRecorder(), r)
	if seen != "198.51.100.22" {
		t.Fatalf("trusted proxy must rewrite RemoteAddr, got %q", seen)
	}
}
