package auth

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMiddleware_StoresServiceAccountPrincipalForClientCredentials(t *testing.T) {
	// Verify that service account principals can be set and retrieved
	ctx := context.Background()
	clientID := "automation-bot-client"
	principal := &PrincipalContext{
		PrincipalType:    PrincipalServiceAccount,
		PrincipalID:      clientID,
		AuthMethod:       AuthMethodClientCredential,
		KeycloakClientID: &clientID,
	}
	ctx = WithPrincipal(ctx, principal)
	retrieved := PrincipalFromContext(ctx)

	assert.NotNil(t, retrieved)
	assert.Equal(t, PrincipalServiceAccount, retrieved.PrincipalType)
	assert.Equal(t, AuthMethodClientCredential, retrieved.AuthMethod)
	assert.Equal(t, clientID, *retrieved.KeycloakClientID)
}
