package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// LocalAuthProvider implements the Provider interface for local username/password auth
type LocalAuthProvider struct {
	store LocalStore
}

// NewLocalAuthProvider creates a new local auth provider
func NewLocalAuthProvider(store LocalStore) *LocalAuthProvider {
	return &LocalAuthProvider{store: store}
}

// GetLoginURL returns empty for local login (no OAuth redirect)
func (p *LocalAuthProvider) GetLoginURL(ctx context.Context, state string) (string, error) {
	return "", nil
}

// HandleCallback is not used for local login
func (p *LocalAuthProvider) HandleCallback(ctx context.Context, r *http.Request) (*UserInfo, error) {
	return nil, errors.New("local auth does not use OAuth callback")
}

// GetLogoutURL returns empty (no external logout redirect)
func (p *LocalAuthProvider) GetLogoutURL(ctx context.Context, r *http.Request) (string, error) {
	return "", nil
}

// ValidateBearerToken is not supported in local mode (cookie sessions only)
func (p *LocalAuthProvider) ValidateBearerToken(ctx context.Context, token string) (*UserInfo, error) {
	return nil, errors.New("bearer tokens not supported in local mode")
}

// Login validates username/password and returns user info
func (p *LocalAuthProvider) Login(ctx context.Context, username, password string) (*UserInfo, error) {
	valid, err := p.store.ValidatePassword(ctx, username, password)
	if err != nil {
		return nil, fmt.Errorf("validate password: %w", err)
	}

	if !valid {
		return nil, errors.New("invalid credentials")
	}

	user, err := p.store.GetByUsername(ctx, username)
	if err != nil {
		return nil, errors.New("invalid credentials")
	}

	return &UserInfo{
		Subject:     user.Subject,
		Email:       user.Email,
		DisplayName: user.DisplayName,
		Groups:      []string{}, // No groups in single-user LOCAL mode
	}, nil
}

// EnsureBootstrapAdmin creates the initial admin if no users exist
func (p *LocalAuthProvider) EnsureBootstrapAdmin(ctx context.Context) error {
	return p.store.EnsureBootstrapAdmin(ctx)
}

// GetUser retrieves a local user by username
func (p *LocalAuthProvider) GetUser(ctx context.Context, username string) (*LocalUser, error) {
	return p.store.GetByUsername(ctx, username)
}
