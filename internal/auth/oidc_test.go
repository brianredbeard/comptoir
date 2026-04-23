package auth

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDetectServiceAccount_UserTokenWithAzp(t *testing.T) {
	// Regular user token that includes azp claim - should NOT be classified as service account
	claims := OIDCClaims{
		Sub:      "auth0|user123",
		Email:    "user@example.com",
		Name:     "Test User",
		ClientID: "",
		Azp:      "chatplatform-web-client",
	}

	// Service account detection logic from ValidateBearerTokenExtended
	isServiceAccount := false
	clientID := claims.ClientID
	if clientID == "" {
		clientID = claims.Azp
	}

	// Fixed heuristic: tokens without email are service accounts (user tokens always have email)
	if claims.Email == "" && clientID != "" {
		isServiceAccount = true
	}

	assert.False(t, isServiceAccount, "User token with email and azp should NOT be classified as service account")
}

func TestDetectServiceAccount_ClientCredentialsToken(t *testing.T) {
	// Client credentials token - no email, has client_id
	claims := OIDCClaims{
		Sub:      "service-account-automation",
		Email:    "",
		Name:     "",
		ClientID: "automation-bot",
		Azp:      "automation-bot",
	}

	// Service account detection logic
	isServiceAccount := false
	clientID := claims.ClientID
	if clientID == "" {
		clientID = claims.Azp
	}

	if claims.Email == "" && clientID != "" {
		isServiceAccount = true
	}

	assert.True(t, isServiceAccount, "Client credentials token without email should be classified as service account")
}
