package auth

import (
	"context"
	"net/http"

	"github.com/redhat/chatplatform/pkg/models"
)

// Provider defines the interface for authentication providers (OIDC, local, etc.)
type Provider interface {
	// GetLoginURL returns the URL to redirect users to for login
	GetLoginURL(ctx context.Context, state string) (string, error)

	// HandleCallback processes the auth callback and returns authenticated user info
	HandleCallback(ctx context.Context, r *http.Request) (*UserInfo, error)

	// GetLogoutURL returns the URL to redirect users to for logout
	GetLogoutURL(ctx context.Context, r *http.Request) (string, error)

	// ValidateBearerToken validates a bearer token and returns user info
	ValidateBearerToken(ctx context.Context, token string) (*UserInfo, error)
}

// UserInfo represents authenticated user information from any provider
type UserInfo struct {
	Subject     string
	Email       string
	DisplayName string
	Groups      []string
}

// ToUser converts UserInfo to a models.User
func (u *UserInfo) ToUser() *models.User {
	return &models.User{
		Subject:     u.Subject,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		Groups:      u.Groups,
	}
}
