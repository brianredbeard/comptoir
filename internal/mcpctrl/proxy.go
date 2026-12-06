package mcpctrl

import (
	"context"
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
		MaxResponseBodySize: 10 * 1024 * 1024, // 10MB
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

	// Execute with timeout. The dial-time SSRF guard re-validates the resolved
	// IP and pins the connection, defending against DNS rebinding in addition to
	// the pre-flight validateEndpoint check above.
	client := NewSafeHTTPClient(cfg.RequestTimeout, cfg.AllowedHosts)
	resp, err := client.Do(proxyReq)
	if err != nil {
		return fmt.Errorf("proxy request failed: %w", err)
	}
	defer resp.Body.Close()

	// Copy only response headers the MCP surface needs. Reflecting arbitrary
	// upstream headers onto the platform origin lets a malicious MCP server set
	// cookies or redirects on the auth origin.
	for _, k := range []string{"Content-Type", "Content-Length", "Cache-Control", "Mcp-Session-Id"} {
		for _, vv := range resp.Header.Values(k) {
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

// ipResolver resolves a host to IPs. net.DefaultResolver satisfies it; tests
// swap netResolver to simulate DNS behavior (e.g. rebinding).
type ipResolver interface {
	LookupIP(ctx context.Context, network, host string) ([]net.IP, error)
}

// netResolver is the resolver used by both the pre-flight check and the dialer.
// Overridden in tests. Both call sites use the SAME resolver so a rebinding
// test can return a public IP at validation and an internal IP at dial.
var netResolver ipResolver = net.DefaultResolver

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
	ips, err := netResolver.LookupIP(context.Background(), "ip", host)
	if err != nil {
		return fmt.Errorf("cannot resolve host %s: %w", host, err)
	}

	for _, ip := range ips {
		if err := checkIP(ip); err != nil {
			return fmt.Errorf("blocked: %s resolves to %v", host, err)
		}
	}

	return nil
}

// checkIP reports an error if ip falls in an SSRF-blocked range: loopback,
// link-local, the unspecified address (0.0.0.0 / ::, which the kernel routes to
// loopback on connect), or an RFC1918/ULA private range.
func checkIP(ip net.IP) error {
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
		return fmt.Errorf("%s (loopback/link-local/unspecified)", ip)
	}
	if isPrivateIP(ip) {
		return fmt.Errorf("%s (private range)", ip)
	}
	return nil
}

// safeDialContext returns a net.Dialer.DialContext wrapper that defends against
// SSRF via DNS rebinding. The pre-flight validateEndpoint check resolves DNS
// once, but the HTTP transport resolves again at connect time — a host under
// attacker control can return a public IP during validation and a
// loopback/internal address at connect. This dialer re-resolves the host,
// rejects the connection if ANY resolved IP is blocked, and then dials a
// validated IP directly so the connection is pinned to an address that passed
// the check. Hosts in allowedHosts are trusted first-party endpoints and bypass
// the private-range block (matching validateEndpoint semantics).
func safeDialContext(allowedHosts []string) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if HostAllowed(host, allowedHosts) {
			return dialer.DialContext(ctx, network, addr)
		}

		ips, err := netResolver.LookupIP(ctx, "ip", host)
		if err != nil {
			return nil, fmt.Errorf("cannot resolve host %s: %w", host, err)
		}
		for _, ip := range ips {
			if err := checkIP(ip); err != nil {
				return nil, fmt.Errorf("SSRF blocked: %s resolves to %v", host, err)
			}
		}

		// Pin to a validated IP so the transport cannot re-resolve to a
		// different (internal) address between validation and connect.
		var lastErr error
		for _, ip := range ips {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		return nil, lastErr
	}
}

// NewSafeTransport returns an *http.Transport whose dialer enforces the SSRF
// policy at connection time (see safeDialContext).
func NewSafeTransport(allowedHosts []string) *http.Transport {
	return &http.Transport{
		DialContext:           safeDialContext(allowedHosts),
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
}

// NewSafeHTTPClient returns an *http.Client that enforces the SSRF policy at
// dial time, closing the DNS-rebinding gap a pre-flight-only check leaves open.
// timeout bounds the whole request; allowedHosts are trusted first-party hosts
// that bypass the private-range block.
func NewSafeHTTPClient(timeout time.Duration, allowedHosts []string) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: NewSafeTransport(allowedHosts),
		// MCP endpoints are allowlisted and should not redirect; refusing
		// redirects prevents credentials from being re-sent to another host.
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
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
