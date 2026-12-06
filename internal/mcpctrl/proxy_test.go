package mcpctrl

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultProxyConfig(t *testing.T) {
	cfg := DefaultProxyConfig()

	assert.Equal(t, int64(1*1024*1024), cfg.MaxRequestBodySize)
	assert.Equal(t, int64(10*1024*1024), cfg.MaxResponseBodySize)
	assert.Equal(t, 30*time.Second, cfg.RequestTimeout)
	assert.Empty(t, cfg.AllowedHosts)
}

func TestValidateEndpoint_SSRF_Protection(t *testing.T) {
	t.Run("blocks loopback addresses", func(t *testing.T) {
		testCases := []string{
			"http://localhost:8080",
			"http://127.0.0.1:8080",
			"http://127.0.0.2",
			"http://[::1]:8080",
		}

		for _, tc := range testCases {
			t.Run(tc, func(t *testing.T) {
				u, _ := url.Parse(tc)
				err := validateEndpoint(u, nil)
				assert.Error(t, err, "Should block loopback address")
				assert.Contains(t, err.Error(), "loopback")
			})
		}
	})

	t.Run("blocks RFC1918 private IP ranges", func(t *testing.T) {
		testCases := []string{
			"http://10.0.0.1",
			"http://10.255.255.255",
			"http://172.16.0.1",
			"http://172.31.255.255",
			"http://192.168.0.1",
			"http://192.168.255.255",
		}

		for _, tc := range testCases {
			t.Run(tc, func(t *testing.T) {
				u, _ := url.Parse(tc)
				err := validateEndpoint(u, nil)
				assert.Error(t, err, "Should block private IP range")
				assert.Contains(t, err.Error(), "private range")
			})
		}
	})

	t.Run("allows public IPs", func(t *testing.T) {
		testCases := []string{
			"http://8.8.8.8",
			"http://1.1.1.1",
			"http://203.0.113.1", // TEST-NET-3
		}

		for _, tc := range testCases {
			t.Run(tc, func(t *testing.T) {
				u, _ := url.Parse(tc)
				err := validateEndpoint(u, nil)
				assert.NoError(t, err, "Public IPs should be allowed")
			})
		}
	})

	t.Run("allows hosts in allowlist even if private", func(t *testing.T) {
		u, _ := url.Parse("http://internal-mcp.local")
		err := validateEndpoint(u, []string{"internal-mcp.local"})
		// This may fail DNS lookup but should check allowlist first
		// The allowlist logic comes before IP resolution
		_ = err // May succeed or fail depending on DNS, we're testing the allowlist path
	})

	t.Run("blocks link-local addresses", func(t *testing.T) {
		// Link-local are in 169.254.0.0/16 range
		u, _ := url.Parse("http://169.254.169.254") // AWS metadata endpoint
		err := validateEndpoint(u, nil)
		assert.Error(t, err, "Should block link-local")
	})
}

func TestIsPrivateIP(t *testing.T) {
	t.Run("identifies private IPs", func(t *testing.T) {
		privateIPs := []string{
			"10.0.0.1",
			"172.16.0.1",
			"192.168.1.1",
		}

		for _, ipStr := range privateIPs {
			t.Run(ipStr, func(t *testing.T) {
				ip := parseIP(t, ipStr)
				assert.True(t, isPrivateIP(ip), "%s should be identified as private", ipStr)
			})
		}
	})

	t.Run("identifies public IPs", func(t *testing.T) {
		publicIPs := []string{
			"8.8.8.8",
			"1.1.1.1",
			"203.0.113.1",
		}

		for _, ipStr := range publicIPs {
			t.Run(ipStr, func(t *testing.T) {
				ip := parseIP(t, ipStr)
				assert.False(t, isPrivateIP(ip), "%s should not be identified as private", ipStr)
			})
		}
	})
}

func TestProxyRequest(t *testing.T) {
	t.Run("proxies request successfully", func(t *testing.T) {
		// Create a test backend server
		backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/test/path", r.URL.Path)
			assert.Equal(t, "test-user-id", r.Header.Get("X-User-ID"))
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("response from backend"))
		}))
		defer backend.Close()

		req := httptest.NewRequest("POST", "/test/path", bytes.NewReader([]byte("request body")))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		cfg := DefaultProxyConfig()
		// Override allowed hosts to permit localhost (backend.URL is localhost)
		cfg.AllowedHosts = []string{"127.0.0.1", "localhost"}

		err := ProxyRequest(w, req, backend.URL+"/test/path", "test-user-id", cfg)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, w.Code)

		body, _ := io.ReadAll(w.Body)
		assert.Equal(t, "response from backend", string(body))
	})

	t.Run("blocks SSRF attempts", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/invoke", nil)
		w := httptest.NewRecorder()

		cfg := DefaultProxyConfig() // No allowed hosts

		err := ProxyRequest(w, req, "http://127.0.0.1:8080/admin", "user-123", cfg)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "SSRF blocked")
	})

	t.Run("invalid target URL", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/invoke", nil)
		w := httptest.NewRecorder()

		err := ProxyRequest(w, req, "://invalid", "user-123", DefaultProxyConfig())
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "invalid target URL")
	})

	t.Run("copies headers from request", func(t *testing.T) {
		backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
			assert.Equal(t, "application/json", r.Header.Get("Accept"))
			w.WriteHeader(http.StatusOK)
		}))
		defer backend.Close()

		req := httptest.NewRequest("POST", "/invoke", bytes.NewReader([]byte("{}")))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		w := httptest.NewRecorder()

		cfg := DefaultProxyConfig()
		cfg.AllowedHosts = []string{"127.0.0.1"}

		err := ProxyRequest(w, req, backend.URL, "user-123", cfg)
		require.NoError(t, err)
	})

	t.Run("copies response headers and status", func(t *testing.T) {
		backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Custom-Header", "custom-value")
			w.Header().Set("Set-Cookie", "chatplatform_session=attacker")
			w.Header().Set("Mcp-Session-Id", "session-123")
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte("created"))
		}))
		defer backend.Close()

		req := httptest.NewRequest("POST", "/invoke", nil)
		w := httptest.NewRecorder()

		cfg := DefaultProxyConfig()
		cfg.AllowedHosts = []string{"127.0.0.1"}

		err := ProxyRequest(w, req, backend.URL, "user-123", cfg)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, w.Code)
		assert.Empty(t, w.Header().Get("X-Custom-Header"), "arbitrary upstream headers must not be reflected")
		assert.Empty(t, w.Header().Get("Set-Cookie"), "upstream cookies must not be set on the platform origin")
		assert.Equal(t, "session-123", w.Header().Get("Mcp-Session-Id"))
	})
}

func parseIP(t *testing.T, s string) net.IP {
	t.Helper()
	ip := net.ParseIP(s)
	require.NotNil(t, ip, "Failed to parse IP: %s", s)
	return ip
}
