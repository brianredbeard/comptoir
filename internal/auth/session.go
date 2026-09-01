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
	UserSub     string
	Email       string
	DisplayName string
	Groups      []string
	Token       *oauth2.Token
	CreatedAt   time.Time
	AuthTime    time.Time // last fresh authentication (from OIDC auth_time) — set on login
	StepUpAt    time.Time // last completed step-up re-authentication — set ONLY by the step-up callback (TM-033)
	Acr         string    // authentication context class ref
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

// UpdateAuthFreshness atomically updates the AuthTime and Acr of a session.
// Returns false if the session is not found; true if the update succeeded.
func (s *MemorySessionStore) UpdateAuthFreshness(id string, authTime time.Time, acr string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	sess, ok := s.sessions[id]
	if !ok {
		return false
	}

	sess.AuthTime = authTime
	sess.Acr = acr
	return true
}

// UpdateStepUpFreshness atomically records a completed step-up on the session by
// setting StepUpAt and Acr. It deliberately does NOT touch AuthTime: step-up
// efficacy (TM-033) requires a marker distinct from ordinary login recency, so
// only the step-up callback path may set StepUpAt. Returns false if the session
// is not found; true if the update succeeded.
func (s *MemorySessionStore) UpdateStepUpFreshness(id string, stepUpAt time.Time, acr string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	sess, ok := s.sessions[id]
	if !ok {
		return false
	}

	sess.StepUpAt = stepUpAt
	sess.Acr = acr
	return true
}

// secureCookies, when true, forces the Secure attribute on cookies regardless of
// the observed request scheme. It is set once at startup from the runtime mode so
// non-dev deployments never issue a cookie without Secure just because a request
// arrived (or appeared to arrive) over plain HTTP. See TM-026.
var secureCookies bool

// SetSecureCookies configures whether auth cookies are always marked Secure.
// Call once at startup with (mode != "dev").
func SetSecureCookies(v bool) { secureCookies = v }

// requestIsSecure reports whether the request arrived over HTTPS, honoring a
// TLS-terminating reverse proxy via X-Forwarded-Proto.
func requestIsSecure(r *http.Request) bool {
	return r != nil && (r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https")
}

// cookieSecure reports whether cookies should carry the Secure attribute:
// unconditionally in non-dev modes, or whenever the request is observed to be
// HTTPS. X-Forwarded-Proto is client-influenceable, so it can only add Secure,
// never remove it (TM-026).
func cookieSecure(r *http.Request) bool {
	return secureCookies || requestIsSecure(r)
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
		Secure:   cookieSecure(r),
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
		Secure:   cookieSecure(r),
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
