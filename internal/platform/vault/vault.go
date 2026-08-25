package vault

import (
	"context"
	"fmt"
	"time"

	vaultapi "github.com/hashicorp/vault/api"
)

// Client wraps the Vault API client
type Client struct {
	client      *vaultapi.Client
	renewCtx    context.Context
	renewCancel context.CancelFunc
}

// NewClient creates a new Vault client. Returns nil if addr is empty.
func NewClient(addr, token string) (*Client, error) {
	if addr == "" {
		return nil, nil
	}

	config := vaultapi.DefaultConfig()
	config.Address = addr

	client, err := vaultapi.NewClient(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create vault client: %w", err)
	}

	if token != "" {
		client.SetToken(token)
	}

	renewCtx, renewCancel := context.WithCancel(context.Background())

	vc := &Client{
		client:      client,
		renewCtx:    renewCtx,
		renewCancel: renewCancel,
	}

	// Start lease renewal goroutine
	go vc.renewLeases()

	return vc, nil
}

// GetSecret reads a secret from Vault at the given path
func (c *Client) GetSecret(path string) (map[string]interface{}, error) {
	if c == nil || c.client == nil {
		return nil, fmt.Errorf("vault client not initialized")
	}

	secret, err := c.client.Logical().Read(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read secret at %s: %w", path, err)
	}

	if secret == nil || secret.Data == nil {
		return nil, fmt.Errorf("no data at path %s", path)
	}

	// Handle KV v2 response format (data is nested under "data" key)
	if data, ok := secret.Data["data"].(map[string]interface{}); ok {
		return data, nil
	}

	// Fallback to KV v1 format
	return secret.Data, nil
}

// Close stops the lease renewal goroutine
func (c *Client) Close() {
	if c != nil && c.renewCancel != nil {
		c.renewCancel()
	}
}

// renewLeases runs in background to renew Vault leases
func (c *Client) renewLeases() {
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-c.renewCtx.Done():
			return
		case <-ticker.C:
			// Token self-renew
			if _, err := c.client.Auth().Token().RenewSelf(0); err != nil {
				// Log error but continue — token might have long TTL
				// In production, this should use structured logging
			}
		}
	}
}

// SetSecret writes a secret to Vault at the given path
func (c *Client) SetSecret(path string, data map[string]interface{}) error {
	if c == nil || c.client == nil {
		return fmt.Errorf("vault client not initialized")
	}

	// KV v2 format requires wrapping data under "data" key
	payload := map[string]interface{}{
		"data": data,
	}

	_, err := c.client.Logical().Write(path, payload)
	if err != nil {
		return fmt.Errorf("failed to write secret at %s: %w", path, err)
	}

	return nil
}
