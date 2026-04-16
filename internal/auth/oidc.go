package auth

import (
	"context"
	"fmt"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// OIDCProvider wraps the OIDC provider and OAuth2 config
type OIDCProvider struct {
	Provider            *oidc.Provider
	Verifier            *oidc.IDTokenVerifier
	AccessTokenVerifier *oidc.IDTokenVerifier // for Bearer token auth (skips aud check)
	OAuth2Config        oauth2.Config
}

// NewOIDCProvider creates an OIDC provider from Keycloak configuration
func NewOIDCProvider(ctx context.Context, issuerURL, clientID, clientSecret, redirectURL string) (*OIDCProvider, error) {
	provider, err := oidc.NewProvider(ctx, issuerURL)
	if err != nil {
		return nil, fmt.Errorf("failed to create OIDC provider: %w", err)
	}

	// ID token verifier (strict audience check for callback flow)
	verifier := provider.Verifier(&oidc.Config{
		ClientID: clientID,
	})

	// Access token verifier (skip audience — Keycloak access tokens have aud: "account")
	accessVerifier := provider.Verifier(&oidc.Config{
		SkipClientIDCheck: true,
	})

	oauth2Config := oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURL,
		Endpoint:     provider.Endpoint(),
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
	}

	return &OIDCProvider{
		Provider:            provider,
		Verifier:            verifier,
		AccessTokenVerifier: accessVerifier,
		OAuth2Config:        oauth2Config,
	}, nil
}

// OIDCClaims represents the claims we extract from the ID token
type OIDCClaims struct {
	Sub         string   `json:"sub"`
	Email       string   `json:"email"`
	Name        string   `json:"name"`
	DisplayName string   `json:"preferred_username"`
	Groups      []string `json:"groups"`
}
