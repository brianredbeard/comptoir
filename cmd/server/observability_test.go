package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TM-010: /metrics and detailed /readyz must not be served to arbitrary
// external callers in non-dev modes.
func TestObservabilityAllowed(t *testing.T) {
	const token = "s3cret-metrics-token"

	newReq := func(remote, authz string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		r.RemoteAddr = remote
		if authz != "" {
			r.Header.Set("Authorization", authz)
		}
		return r
	}

	tests := []struct {
		name   string
		nonDev bool
		token  string
		remote string
		authz  string
		want   bool
	}{
		{"dev mode open to external", false, "", "203.0.113.9:5555", "", true},
		{"non-dev external no token denied", true, token, "203.0.113.9:5555", "", false},
		{"non-dev external wrong token denied", true, token, "203.0.113.9:5555", "Bearer nope", false},
		{"non-dev external valid token allowed", true, token, "203.0.113.9:5555", "Bearer " + token, true},
		{"non-dev private peer without token denied", true, token, "10.1.2.3:9090", "", false},
		{"non-dev loopback peer without token denied", true, "", "127.0.0.1:9090", "", false},
		{"non-dev external no token configured denied", true, "", "198.51.100.4:9090", "", false},
		{"non-dev bare-ip private peer without token denied", true, "", "192.168.5.5", "", false},
		{"non-dev private peer with token allowed", true, token, "10.1.2.3:9090", "Bearer " + token, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := observabilityAllowed(newReq(tc.remote, tc.authz), tc.nonDev, tc.token)
			if got != tc.want {
				t.Fatalf("observabilityAllowed = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBearerTokenMatches(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer abc123")
	if !bearerTokenMatches(r, "abc123") {
		t.Fatal("expected match")
	}
	if bearerTokenMatches(r, "abc124") {
		t.Fatal("unexpected match on wrong token")
	}
	r.Header.Set("Authorization", "abc123") // missing prefix
	if bearerTokenMatches(r, "abc123") {
		t.Fatal("must require Bearer prefix")
	}
}
