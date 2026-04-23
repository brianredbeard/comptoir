package auth

import (
	"context"

	"github.com/redhat/chatplatform/pkg/models"
)

type contextKey string

const userContextKey contextKey = "user"
const accessTokenContextKey contextKey = "access_token"

// WithUser stores a user in the context
func WithUser(ctx context.Context, user *models.User) context.Context {
	return context.WithValue(ctx, userContextKey, user)
}

// UserFromContext retrieves the authenticated user from the context
func UserFromContext(ctx context.Context) *models.User {
	user, _ := ctx.Value(userContextKey).(*models.User)
	return user
}

// WithAccessToken stores the raw access token in the context
func WithAccessToken(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, accessTokenContextKey, token)
}

// AccessTokenFromContext retrieves the raw access token from the context
func AccessTokenFromContext(ctx context.Context) string {
	token, _ := ctx.Value(accessTokenContextKey).(string)
	return token
}
