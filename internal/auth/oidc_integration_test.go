//go:build integration

// Integration smoke test for bearer-token audience binding (N2). Excluded from
// the default build; run against a live Keycloak with:
//
//	CHATPLATFORM_KEYCLOAK_URL=https://kc.example.com \
//	CHATPLATFORM_KEYCLOAK_REALM=chatplatform \
//	CHATPLATFORM_KEYCLOAK_CLIENT_ID=chatplatform-app \
//	SMOKE_APP_TOKEN=<access token issued FOR chatplatform-app> \
//	SMOKE_FOREIGN_TOKEN=<access token issued for a DIFFERENT realm client> \
//	go test -tags integration -run TestBearerAudience_Smoke ./internal/auth/ -v
//
// It asserts the app's own token is accepted and a foreign-client token is
// rejected. Any of the env vars being unset skips the test.
package auth

import (
	"context"
	"fmt"
	"os"
	"testing"
)

func TestBearerAudience_Smoke(t *testing.T) {
	issuer := os.Getenv("CHATPLATFORM_KEYCLOAK_URL")
	realm := os.Getenv("CHATPLATFORM_KEYCLOAK_REALM")
	clientID := os.Getenv("CHATPLATFORM_KEYCLOAK_CLIENT_ID")
	appToken := os.Getenv("SMOKE_APP_TOKEN")
	foreignToken := os.Getenv("SMOKE_FOREIGN_TOKEN")
	if issuer == "" || realm == "" || clientID == "" || appToken == "" || foreignToken == "" {
		t.Skip("set CHATPLATFORM_KEYCLOAK_* and SMOKE_APP_TOKEN/SMOKE_FOREIGN_TOKEN to run")
	}

	ctx := context.Background()
	issuerURL := fmt.Sprintf("%s/realms/%s", issuer, realm)
	oidc, err := NewOIDCProvider(ctx, issuerURL, clientID, "", "http://localhost/callback", nil)
	if err != nil {
		t.Fatalf("NewOIDCProvider: %v", err)
	}
	provider := NewOIDCAuthProvider(oidc)

	if _, err := provider.ValidateBearerToken(ctx, appToken); err != nil {
		t.Errorf("app token should be accepted, got: %v", err)
	}
	if _, err := provider.ValidateBearerToken(ctx, foreignToken); err == nil {
		t.Error("foreign-client token must be rejected (audience binding)")
	}
}
