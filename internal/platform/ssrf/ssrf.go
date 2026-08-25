// Package ssrf provides a reusable, DNS-rebinding-resistant guard for outbound
// HTTP requests to admin- or user-influenced destinations. Link-local (which
// includes the 169.254.169.254 cloud-metadata endpoint) and the unspecified
// address are ALWAYS blocked; loopback and private (RFC1918/ULA) ranges are
// gated by policy so legitimate internal targets (e.g. self-hosted LLM
// providers) can be permitted where appropriate (TM-022).
package ssrf

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"
)

// Policy configures which resolved destination IPs are permitted. Hosts listed
// in AllowedHosts bypass all IP checks (trusted first-party endpoints).
type Policy struct {
	AllowLoopback bool
	AllowPrivate  bool
	AllowedHosts  []string
}

// resolver resolves a host to IPs. net.DefaultResolver satisfies it; tests swap
// netResolver. The pre-flight check and the dialer share the same resolver so a
// rebinding test can vary answers between validation and connect.
type resolver interface {
	LookupIP(ctx context.Context, network, host string) ([]net.IP, error)
}

var netResolver resolver = net.DefaultResolver

func hostAllowed(host string, allowed []string) bool {
	for _, a := range allowed {
		if host == a {
			return true
		}
	}
	return false
}

// checkIP reports an error if ip is blocked under the policy.
func (p Policy) checkIP(ip net.IP) error {
	if ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return fmt.Errorf("%s (link-local/unspecified)", ip)
	}
	if ip.IsLoopback() && !p.AllowLoopback {
		return fmt.Errorf("%s (loopback)", ip)
	}
	if ip.IsPrivate() && !p.AllowPrivate {
		return fmt.Errorf("%s (private range)", ip)
	}
	return nil
}

// ValidateURL parses rawURL, requires an http/https scheme and a host, resolves
// the host, and rejects it if any resolved IP is blocked under the policy.
// Allowlisted hosts skip the IP check. This is a pre-flight gate; SafeHTTPClient
// additionally enforces the policy at dial time.
func ValidateURL(rawURL string, p Policy) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid endpoint URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported endpoint scheme %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("endpoint URL has no host")
	}
	if hostAllowed(host, p.AllowedHosts) {
		return nil
	}
	ips, err := netResolver.LookupIP(context.Background(), "ip", host)
	if err != nil {
		return fmt.Errorf("cannot resolve host %s: %w", host, err)
	}
	for _, ip := range ips {
		if err := p.checkIP(ip); err != nil {
			return fmt.Errorf("blocked: %s resolves to %v", host, err)
		}
	}
	return nil
}

// safeDialContext re-resolves and pins the destination IP at connect time,
// closing the DNS-rebinding gap a pre-flight-only check leaves open: it rejects
// the connection if any resolved IP is blocked, then dials a validated IP
// directly so the transport cannot re-resolve to a different address.
func safeDialContext(p Policy) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if hostAllowed(host, p.AllowedHosts) {
			return dialer.DialContext(ctx, network, addr)
		}
		ips, err := netResolver.LookupIP(ctx, "ip", host)
		if err != nil {
			return nil, fmt.Errorf("cannot resolve host %s: %w", host, err)
		}
		for _, ip := range ips {
			if err := p.checkIP(ip); err != nil {
				return nil, fmt.Errorf("SSRF blocked: %s resolves to %v", host, err)
			}
		}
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

// SafeHTTPClient returns an *http.Client that enforces the policy at dial time.
// timeout bounds the whole request.
func SafeHTTPClient(timeout time.Duration, p Policy) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext:           safeDialContext(p),
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          100,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
		},
	}
}
