package mcpctrl

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

// ProxyConfig holds proxy security settings
type ProxyConfig struct {
	MaxRequestBodySize  int64
	MaxResponseBodySize int64
	RequestTimeout      time.Duration
	AllowedHosts        []string // if empty, block RFC1918/loopback
}

// DefaultProxyConfig returns safe defaults
func DefaultProxyConfig() ProxyConfig {
	return ProxyConfig{
		MaxRequestBodySize:  1 * 1024 * 1024,  // 1MB
		MaxResponseBodySize: 10 * 1024 * 1024,  // 10MB
		RequestTimeout:      30 * time.Second,
	}
}

// ProxyRequest forwards an HTTP request to an MCP container endpoint
func ProxyRequest(w http.ResponseWriter, r *http.Request, targetURL string, userID string, cfg ProxyConfig) error {
	// Validate target URL
	parsed, err := url.Parse(targetURL)
	if err != nil {
		return fmt.Errorf("invalid target URL: %w", err)
	}

	// SSRF protection
	if err := validateEndpoint(parsed, cfg.AllowedHosts); err != nil {
		return fmt.Errorf("SSRF blocked: %w", err)
	}

	// Limit request body
	body := http.MaxBytesReader(w, r.Body, cfg.MaxRequestBodySize)

	// Create proxy request
	proxyReq, err := http.NewRequestWithContext(r.Context(), r.Method, targetURL, body)
	if err != nil {
		return fmt.Errorf("create proxy request: %w", err)
	}

	// Copy relevant headers
	proxyReq.Header.Set("Content-Type", r.Header.Get("Content-Type"))
	proxyReq.Header.Set("Accept", r.Header.Get("Accept"))
	proxyReq.Header.Set("X-User-ID", userID)

	// Execute with timeout
	client := &http.Client{Timeout: cfg.RequestTimeout}
	resp, err := client.Do(proxyReq)
	if err != nil {
		return fmt.Errorf("proxy request failed: %w", err)
	}
	defer resp.Body.Close()

	// Copy response headers
	for k, v := range resp.Header {
		for _, vv := range v {
			w.Header().Add(k, vv)
		}
	}
	w.WriteHeader(resp.StatusCode)

	// Copy response body with size limit
	limitedBody := io.LimitReader(resp.Body, cfg.MaxResponseBodySize)
	io.Copy(w, limitedBody)

	return nil
}

// ValidateEndpointURL parses rawURL and checks it against the SSRF policy
// (blocks RFC1918/loopback/link-local unless the host is explicitly allowed).
// Exported for reuse by the MCP tool-execution path.
func ValidateEndpointURL(rawURL string, allowedHosts []string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid endpoint URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported endpoint scheme %q", u.Scheme)
	}
	return validateEndpoint(u, allowedHosts)
}

// HostAllowed reports whether host is in the explicit allowlist of trusted
// first-party hosts (those permitted to receive a forwarded user token).
func HostAllowed(host string, allowedHosts []string) bool {
	for _, a := range allowedHosts {
		if host == a {
			return true
		}
	}
	return false
}

// validateEndpoint checks for SSRF — blocks RFC1918, loopback, link-local
func validateEndpoint(u *url.URL, allowedHosts []string) error {
	host := u.Hostname()

	// Check allowlist first
	for _, allowed := range allowedHosts {
		if host == allowed {
			return nil
		}
	}

	// Resolve hostname to IP
	ips, err := net.LookupIP(host)
	if err != nil {
		return fmt.Errorf("cannot resolve host %s: %w", host, err)
	}

	for _, ip := range ips {
		if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
			return fmt.Errorf("blocked: %s resolves to %s (loopback/link-local)", host, ip)
		}
		// RFC 1918 private ranges
		if isPrivateIP(ip) {
			return fmt.Errorf("blocked: %s resolves to %s (private range)", host, ip)
		}
	}

	return nil
}

func isPrivateIP(ip net.IP) bool {
	privateRanges := []struct {
		network string
	}{
		{"10.0.0.0/8"},
		{"172.16.0.0/12"},
		{"192.168.0.0/16"},
		{"fc00::/7"},
	}

	for _, r := range privateRanges {
		_, cidr, _ := net.ParseCIDR(r.network)
		if cidr.Contains(ip) {
			return true
		}
	}
	return false
}
