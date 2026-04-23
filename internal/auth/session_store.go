package auth

import "context"

// SessionStoreInterface defines the contract for session storage
type SessionStoreInterface interface {
	// Create generates a new session ID and stores the data
	Create(ctx context.Context, data *SessionData) (string, error)

	// Get retrieves session data by ID
	Get(ctx context.Context, id string) (*SessionData, bool)

	// Delete removes a session
	Delete(ctx context.Context, id string)
}
