package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

const (
	sessionCookieName = "chatplatform_session"
	sessionMaxAge     = 15 * 60 // 15 minutes
)

// SessionData holds session state server-side
type SessionData struct {
	UserSub      string
	Email        string
	DisplayName  string
	Groups       []string
	Token        *oauth2.Token
	CreatedAt    time.Time
}

// SessionStore is an in-memory session store (deprecated: use MemorySessionStore)
type SessionStore = MemorySessionStore

// MemorySessionStore is an in-memory session store
type MemorySessionStore struct {
	mu       sync.RWMutex
	sessions map[string]*SessionData
}

// NewSessionStore creates a new session store (deprecated: use NewMemorySessionStore)
func NewSessionStore() *SessionStore {
	return NewMemorySessionStore()
}

// NewMemorySessionStore creates a new in-memory session store
func NewMemorySessionStore() *MemorySessionStore {
	return &MemorySessionStore{
		sessions: make(map[string]*SessionData),
	}
}

// Create generates a new session ID and stores the data
func (s *MemorySessionStore) Create(ctx context.Context, data *SessionData) (string, error) {
	id, err := generateSessionID()
	if err != nil {
		return "", err
	}

	data.CreatedAt = time.Now()

	s.mu.Lock()
	s.sessions[id] = data
	s.mu.Unlock()

	return id, nil
}

// Get retrieves session data by ID
func (s *MemorySessionStore) Get(ctx context.Context, id string) (*SessionData, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, ok := s.sessions[id]
	if !ok {
		return nil, false
	}

	// Check expiry
	if time.Since(data.CreatedAt) > time.Duration(sessionMaxAge)*time.Second {
		return nil, false
	}

	return data, true
}

// Delete removes a session
func (s *MemorySessionStore) Delete(ctx context.Context, id string) {
	s.mu.Lock()
	delete(s.sessions, id)
	s.mu.Unlock()
}

// requestIsSecure reports whether the request arrived over HTTPS, honoring a
// TLS-terminating reverse proxy via X-Forwarded-Proto.
func requestIsSecure(r *http.Request) bool {
	return r != nil && (r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https")
}

// SetSessionCookie sets the session cookie on the response. Secure is derived
// from the request scheme so the session ID is not sent in cleartext on HTTPS
// deployments (mirrors the oauth_state cookie).
func SetSessionCookie(w http.ResponseWriter, r *http.Request, sessionID string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sessionID,
		Path:     "/",
		MaxAge:   sessionMaxAge,
		HttpOnly: true,
		Secure:   requestIsSecure(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearSessionCookie removes the session cookie, matching the attributes used
// when it was set so browsers reliably clear it.
func ClearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   requestIsSecure(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// GetSessionID extracts the session ID from the request cookie
func GetSessionID(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func generateSessionID() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
