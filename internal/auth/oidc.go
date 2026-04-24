package auth

import (
	"context"
	"fmt"
	"net/http"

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
	ClientID    string   `json:"client_id"`    // Present in client credentials tokens
	Azp         string   `json:"azp"`          // Authorized party - present in client credentials
	TokenUse    string   `json:"token_use"`    // "access" for access tokens
	GrantType   string   `json:"grant_type"`   // May indicate client_credentials
}

// OIDCAuthProvider implements the Provider interface using OIDC/Keycloak
type OIDCAuthProvider struct {
	oidc *OIDCProvider
}

// NewOIDCAuthProvider wraps an OIDCProvider to implement the Provider interface
func NewOIDCAuthProvider(oidc *OIDCProvider) *OIDCAuthProvider {
	return &OIDCAuthProvider{oidc: oidc}
}

// GetOIDC returns the underlying OIDC provider (for backward compatibility during transition)
func (p *OIDCAuthProvider) GetOIDC() *OIDCProvider {
	return p.oidc
}

// GetLoginURL returns the OAuth2 authorization URL
func (p *OIDCAuthProvider) GetLoginURL(ctx context.Context, state string) (string, error) {
	if p.oidc == nil {
		return "", fmt.Errorf("OIDC provider not configured")
	}
	return p.oidc.OAuth2Config.AuthCodeURL(state), nil
}

// HandleCallback processes the OAuth2 callback and returns user info
func (p *OIDCAuthProvider) HandleCallback(ctx context.Context, r *http.Request) (*UserInfo, error) {
	if p.oidc == nil {
		return nil, fmt.Errorf("OIDC provider not configured")
	}

	code := r.URL.Query().Get("code")
	if code == "" {
		return nil, fmt.Errorf("authorization code not provided")
	}

	token, err := p.oidc.OAuth2Config.Exchange(ctx, code)
	if err != nil {
		return nil, fmt.Errorf("token exchange failed: %w", err)
	}

	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok {
		return nil, fmt.Errorf("no ID token in response")
	}

	idToken, err := p.oidc.Verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return nil, fmt.Errorf("ID token verification failed: %w", err)
	}

	var claims OIDCClaims
	if err := idToken.Claims(&claims); err != nil {
		return nil, fmt.Errorf("failed to parse claims: %w", err)
	}

	displayName := claims.Name
	if displayName == "" {
		displayName = claims.DisplayName
	}
	if displayName == "" {
		displayName = claims.Email
	}

	return &UserInfo{
		Subject:     claims.Sub,
		Email:       claims.Email,
		DisplayName: displayName,
		Groups:      claims.Groups,
	}, nil
}

// GetLogoutURL returns the Keycloak logout URL
func (p *OIDCAuthProvider) GetLogoutURL(ctx context.Context, r *http.Request) (string, error) {
	if p.oidc == nil || p.oidc.Provider == nil {
		return "", nil // No OIDC logout needed
	}

	issuer := p.oidc.Provider.Endpoint().AuthURL
	logoutURL := issuer[:len(issuer)-len("/auth")] + "/logout"
	redirectURI := "http://" + r.Host + "/"

	return logoutURL + "?client_id=" + p.oidc.OAuth2Config.ClientID + "&post_logout_redirect_uri=" + redirectURI, nil
}

// ExtendedValidator defines providers that support service account detection
type ExtendedValidator interface {
	ValidateBearerTokenExtended(ctx context.Context, token string) (*BearerIdentity, error)
}

// BearerIdentity extends UserInfo with service account detection
type BearerIdentity struct {
	SubjectType     PrincipalType
	Subject         string
	Email           string
	DisplayName     string
	ClientID        string
	Groups          []string
	IsServiceAccount bool
}

// ValidateBearerToken validates an OIDC bearer token and returns identity info
func (p *OIDCAuthProvider) ValidateBearerToken(ctx context.Context, token string) (*UserInfo, error) {
	if p.oidc == nil {
		return nil, fmt.Errorf("OIDC provider not configured")
	}

	tokenSource := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token})
	userInfo, err := p.oidc.Provider.UserInfo(ctx, tokenSource)
	if err != nil {
		return nil, fmt.Errorf("userinfo validation failed: %w", err)
	}

	var claims OIDCClaims
	if err := userInfo.Claims(&claims); err != nil {
		return nil, fmt.Errorf("failed to extract claims: %w", err)
	}

	displayName := claims.Name
	if displayName == "" {
		displayName = claims.DisplayName
	}
	if displayName == "" {
		displayName = claims.Email
	}

	return &UserInfo{
		Subject:     claims.Sub,
		Email:       claims.Email,
		DisplayName: displayName,
		Groups:      claims.Groups,
	}, nil
}

// ValidateBearerTokenExtended validates a bearer token and detects service accounts
func (p *OIDCAuthProvider) ValidateBearerTokenExtended(ctx context.Context, token string) (*BearerIdentity, error) {
	if p.oidc == nil {
		return nil, fmt.Errorf("OIDC provider not configured")
	}

	tokenSource := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token})
	userInfo, err := p.oidc.Provider.UserInfo(ctx, tokenSource)
	if err != nil {
		return nil, fmt.Errorf("userinfo validation failed: %w", err)
	}

	var claims OIDCClaims
	if err := userInfo.Claims(&claims); err != nil {
		return nil, fmt.Errorf("failed to extract claims: %w", err)
	}

	displayName := claims.Name
	if displayName == "" {
		displayName = claims.DisplayName
	}
	if displayName == "" {
		displayName = claims.Email
	}

	// Detect service account: no email AND client_id/azp present
	isServiceAccount := false
	clientID := claims.ClientID
	if clientID == "" {
		clientID = claims.Azp
	}

	// Service account heuristic: tokens without email are service accounts (user tokens always have email)
	if claims.Email == "" && clientID != "" {
		isServiceAccount = true
	}

	subjectType := PrincipalUser
	if isServiceAccount {
		subjectType = PrincipalServiceAccount
	}

	return &BearerIdentity{
		SubjectType:      subjectType,
		Subject:          claims.Sub,
		Email:            claims.Email,
		DisplayName:      displayName,
		ClientID:         clientID,
		Groups:           claims.Groups,
		IsServiceAccount: isServiceAccount,
	}, nil
}

