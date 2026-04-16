package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/zalando/go-keyring"
)

const (
	keyringService = "chatplatform-cli"
	keyringUser    = "tokens"
	configDir      = ".config/chatui"
)

// StoredTokens holds the persisted auth tokens
type StoredTokens struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	ServerURL    string    `json:"server_url"`
}

// SaveTokens stores tokens in OS keyring with file fallback
func SaveTokens(tokens *StoredTokens) error {
	data, err := json.Marshal(tokens)
	if err != nil {
		return err
	}

	// Try OS keyring first
	if err := keyring.Set(keyringService, keyringUser, string(data)); err == nil {
		return nil
	}

	// Fallback to file
	return saveTokensToFile(data)
}

// LoadTokens retrieves stored tokens
func LoadTokens() (*StoredTokens, error) {
	// Try OS keyring first
	if data, err := keyring.Get(keyringService, keyringUser); err == nil {
		var tokens StoredTokens
		if err := json.Unmarshal([]byte(data), &tokens); err == nil {
			return &tokens, nil
		}
	}

	// Fallback to file
	return loadTokensFromFile()
}

// ClearTokens removes stored tokens
func ClearTokens() {
	keyring.Delete(keyringService, keyringUser)
	path := tokensFilePath()
	os.Remove(path)
}

func tokensFilePath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, configDir, "tokens.json")
}

func saveTokensToFile(data []byte) error {
	path := tokensFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

func loadTokensFromFile() (*StoredTokens, error) {
	data, err := os.ReadFile(tokensFilePath())
	if err != nil {
		return nil, fmt.Errorf("no stored tokens: %w", err)
	}
	var tokens StoredTokens
	if err := json.Unmarshal(data, &tokens); err != nil {
		return nil, err
	}
	return &tokens, nil
}
