package vault

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewClient_NoVaultAddr(t *testing.T) {
	// When Vault addr is empty, should return nil client without error
	client, err := NewClient("", "")
	assert.NoError(t, err)
	assert.Nil(t, client)
}

func TestNewClient_WithAddr(t *testing.T) {
	// When Vault addr is set, should create client
	// Actual connection is tested in integration tests
	client, err := NewClient("http://vault:8200", "test-token")
	assert.NoError(t, err)
	assert.NotNil(t, client)
}
