package main

import (
	"crypto/subtle"
	"net"
	"net/http"
	"strings"
)

// observabilityAllowed reports whether a request may see the detailed
// observability surfaces (/metrics and the verbose /readyz body), which leak
// internal metrics and deployment topology and so must not be exposed to
// arbitrary external callers (TM-010).
//
// Policy:
//   - dev mode: always allowed (local development convenience);
//   - a valid Bearer token matching CHATPLATFORM_METRICS_TOKEN (constant-time);
//   - or a request whose direct peer is on a loopback/private network, i.e. an
//     in-cluster Prometheus scraper. RemoteAddr is trustworthy here because the
//     trusted-proxy middleware (TM-012) only rewrites it for allowlisted proxies.
func observabilityAllowed(r *http.Request, nonDev bool, token string) bool {
	if !nonDev {
		return true
	}
	// In non-dev modes the token is the only authorization. A private
	// RemoteAddr is not a trust boundary: behind an ingress/reverse proxy every
	// external request appears to originate from a private proxy address.
	return token != "" && bearerTokenMatches(r, token)
}

// bearerTokenMatches reports whether the Authorization header carries the given
// bearer token, compared in constant time to avoid leaking it via timing.
func bearerTokenMatches(r *http.Request, token string) bool {
	const prefix = "Bearer "
	authz := r.Header.Get("Authorization")
	if !strings.HasPrefix(authz, prefix) {
		return false
	}
	got := authz[len(prefix):]
	return subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1
}

// remoteIsLoopbackOrPrivate parses a "host:port" RemoteAddr and reports whether
// the host is a loopback or RFC1918/ULA private address.
func remoteIsLoopbackOrPrivate(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr // may already be a bare IP
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate()
}
