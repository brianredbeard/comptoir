package vault

import "os"

// SecretReader reads a secret map from a path. *Client satisfies it; tests use a
// fake.
type SecretReader interface {
	GetSecret(path string) (map[string]interface{}, error)
}

// ResolveSecret returns a secret value, preferring Vault (reader.GetSecret(path),
// field) when a reader is configured and the value is present there, and falling
// back to the environment variable otherwise. It returns the value and its
// source ("vault", "env", or "" when unset) for startup logging. A Vault read
// error is treated as "not in Vault" so the env fallback still applies (TM-008).
func ResolveSecret(reader SecretReader, path, field, envVar string) (value, source string) {
	if reader != nil && path != "" {
		if data, err := reader.GetSecret(path); err == nil {
			if v, ok := data[field].(string); ok && v != "" {
				return v, "vault"
			}
		}
	}
	if v := os.Getenv(envVar); v != "" {
		return v, "env"
	}
	return "", ""
}
