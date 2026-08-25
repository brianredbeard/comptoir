// Command secrets-init generates a fresh AES-256 encryption key and gateway
// HMAC secret and writes them to Vault, so operators can provision per-install
// secrets without ever placing key material in .env files (TM-008).
//
// Usage:
//
//	CHATPLATFORM_VAULT_ADDR=https://vault:8200 \
//	CHATPLATFORM_VAULT_TOKEN=... \
//	  go run ./cmd/secrets-init [-force]
//
// The server reads these back at startup via Vault (env vars remain a fallback).
package main

import (
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"os"

	"github.com/redhat/chatplatform/internal/platform/vault"
)

func main() {
	force := flag.Bool("force", false, "overwrite existing secrets at the path")
	flag.Parse()

	addr := os.Getenv("CHATPLATFORM_VAULT_ADDR")
	token := os.Getenv("CHATPLATFORM_VAULT_TOKEN")
	if addr == "" || token == "" {
		fatal("CHATPLATFORM_VAULT_ADDR and CHATPLATFORM_VAULT_TOKEN must be set")
	}
	path := os.Getenv("CHATPLATFORM_VAULT_SECRETS_PATH")
	if path == "" {
		path = "secret/data/chatplatform/keys"
	}

	client, err := vault.NewClient(addr, token)
	if err != nil || client == nil {
		fatal(fmt.Sprintf("vault client: %v", err))
	}
	defer client.Close()

	if !*force {
		if data, err := client.GetSecret(path); err == nil {
			if _, ok := data["encryption_key"]; ok {
				fatal(fmt.Sprintf("secrets already exist at %s (use -force to overwrite)", path))
			}
		}
	}

	encKey, err := randomHex(32)
	if err != nil {
		fatal(err.Error())
	}
	hmacSecret, err := randomHex(32)
	if err != nil {
		fatal(err.Error())
	}

	if err := client.SetSecret(path, map[string]interface{}{
		"encryption_key":      encKey,
		"gateway_hmac_secret": hmacSecret,
	}); err != nil {
		fatal(fmt.Sprintf("write secrets: %v", err))
	}

	// Never print the secret values themselves.
	fmt.Printf("wrote encryption_key and gateway_hmac_secret to %s\n", path)
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}
