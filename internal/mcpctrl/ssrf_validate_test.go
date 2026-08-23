package mcpctrl

import "testing"

func TestValidateEndpointURL(t *testing.T) {
	cases := []struct {
		name    string
		url     string
		allowed []string
		wantErr bool
	}{
		{"public host ok", "https://1.1.1.1/mcp", nil, false},
		{"loopback blocked", "http://127.0.0.1:8080/", nil, true},
		{"loopback allowlisted", "http://127.0.0.1:8080/", []string{"127.0.0.1"}, false},
		{"link-local metadata blocked", "http://169.254.169.254/latest/meta-data/", nil, true},
		{"bad scheme blocked", "file:///etc/passwd", nil, true},
		{"unparseable blocked", "http://[::1", nil, true},
		// Unspecified addresses route to loopback on Linux (connect(0.0.0.0) -> 127.0.0.1),
		// so they must be blocked just like loopback.
		{"unspecified v4 blocked", "http://0.0.0.0:8080/", nil, true},
		{"unspecified v6 blocked", "http://[::]:8080/", nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateEndpointURL(c.url, c.allowed)
			if (err != nil) != c.wantErr {
				t.Errorf("ValidateEndpointURL(%q) err=%v, wantErr=%v", c.url, err, c.wantErr)
			}
		})
	}
}

func TestHostAllowed(t *testing.T) {
	allowed := []string{"mcp.internal", "tools.corp"}
	if !HostAllowed("mcp.internal", allowed) {
		t.Error("expected allowlisted host to be allowed")
	}
	if HostAllowed("evil.example.com", allowed) {
		t.Error("non-allowlisted host must not be allowed (no user-token forwarding)")
	}
	if HostAllowed("mcp.internal", nil) {
		t.Error("empty allowlist must allow nothing")
	}
}
