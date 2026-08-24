package main

import (
	"fmt"
	"net"
	"net/http"
	"strings"
)

// parseCIDRs converts a list of CIDR blocks or bare IP addresses into
// *net.IPNet ranges. A bare IP is treated as a single-host range (/32 or /128).
// An empty input yields a nil slice, which disables proxy-header trust entirely.
func parseCIDRs(entries []string) ([]*net.IPNet, error) {
	var nets []*net.IPNet
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if !strings.Contains(e, "/") {
			ip := net.ParseIP(e)
			if ip == nil {
				return nil, fmt.Errorf("invalid IP or CIDR %q", e)
			}
			bits := 32
			if ip.To4() == nil {
				bits = 128
			}
			nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		_, n, err := net.ParseCIDR(e)
		if err != nil {
			return nil, fmt.Errorf("invalid CIDR %q: %w", e, err)
		}
		nets = append(nets, n)
	}
	return nets, nil
}

// trustedRealIP rewrites r.RemoteAddr from the client-supplied X-Real-IP /
// X-Forwarded-For headers ONLY when the direct network peer is an allowlisted
// proxy. Without a matching trusted proxy (including when the allowlist is
// empty) the headers are ignored and the real transport peer is preserved, so a
// client cannot spoof its source IP to evade per-IP rate limiting or poison
// audit attribution. See TM-012. This replaces chi's middleware.RealIP, which
// trusts those headers unconditionally.
func trustedRealIP(trusted []*net.IPNet) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ip := realIPFromRequest(r, trusted); ip != "" {
				r.RemoteAddr = ip
			}
			next.ServeHTTP(w, r)
		})
	}
}

// realIPFromRequest returns the derived client IP when the direct peer is a
// trusted proxy, or "" to signal that r.RemoteAddr should be left untouched.
func realIPFromRequest(r *http.Request, trusted []*net.IPNet) string {
	if len(trusted) == 0 {
		return ""
	}
	peerHost := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		peerHost = h
	}
	peerIP := net.ParseIP(peerHost)
	if peerIP == nil || !ipInAny(peerIP, trusted) {
		return ""
	}

	// Prefer X-Real-IP; fall back to the left-most X-Forwarded-For entry (the
	// originating client as recorded by the trusted proxy).
	if xrip := strings.TrimSpace(r.Header.Get("X-Real-IP")); xrip != "" {
		if net.ParseIP(xrip) != nil {
			return xrip
		}
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		first := strings.TrimSpace(strings.Split(xff, ",")[0])
		if net.ParseIP(first) != nil {
			return first
		}
	}
	return ""
}

func ipInAny(ip net.IP, nets []*net.IPNet) bool {
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}
