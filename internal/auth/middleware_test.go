package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserFromSession(t *testing.T) {
	t.Run("converts session data to user model", func(t *testing.T) {
		data := &SessionData{
			UserSub:     "auth0|123",
			Email:       "alice@example.com",
			DisplayName: "Alice",
			Groups:      []string{"engineering"},
		}

		user := userFromSession(data)

		assert.Equal(t, "auth0|123", user.Subject)
		assert.Equal(t, "alice@example.com", user.Email)
		assert.Equal(t, "Alice", user.DisplayName)
		assert.Equal(t, []string{"engineering"}, user.Groups)
	})
}

func TestMiddleware_NoAuth(t *testing.T) {
	sessions := NewSessionStore()
	users := &UserStore{}

	mw := Middleware(sessions, users, nil, nil, nil)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	wrapped := mw(handler)
	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()

	wrapped.ServeHTTP(w, req)

	// When no auth credentials are provided, middleware returns 401
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestMiddleware_StoresPrincipalForSession(t *testing.T) {
	// Verify that PrincipalContext and helpers exist
	ctx := context.Background()
	principal := &PrincipalContext{
		PrincipalType: PrincipalUser,
		AuthMethod:    AuthMethodSession,
	}
	ctx = WithPrincipal(ctx, principal)
	retrieved := PrincipalFromContext(ctx)

	assert.NotNil(t, retrieved)
	assert.Equal(t, PrincipalUser, retrieved.PrincipalType)
	assert.Equal(t, AuthMethodSession, retrieved.AuthMethod)
}

func TestMiddleware_StoresPrincipalForPAT(t *testing.T) {
	// Verify PAT principal can be set
	ctx := context.Background()
	principal := &PrincipalContext{
		PrincipalType: PrincipalUser,
		AuthMethod:    AuthMethodPAT,
		Scopes:        []string{"chat:read"},
	}
	ctx = WithPrincipal(ctx, principal)
	retrieved := PrincipalFromContext(ctx)

	assert.NotNil(t, retrieved)
	assert.Equal(t, AuthMethodPAT, retrieved.AuthMethod)
	assert.Equal(t, []string{"chat:read"}, retrieved.Scopes)
}

func TestMiddleware_StoresPrincipalForOIDCBearer(t *testing.T) {
	// Verify OIDC bearer principal can be set
	ctx := context.Background()
	principal := &PrincipalContext{
		PrincipalType: PrincipalUser,
		AuthMethod:    AuthMethodOIDCBearer,
	}
	ctx = WithPrincipal(ctx, principal)
	retrieved := PrincipalFromContext(ctx)

	assert.NotNil(t, retrieved)
	assert.Equal(t, AuthMethodOIDCBearer, retrieved.AuthMethod)
}

func TestBearerTokenPropagation_PATPath(t *testing.T) {
	// Verify that WithAccessToken stores the bearer token
	// and AccessTokenFromContext retrieves it correctly
	ctx := context.Background()
	token := "cpat_abc123def456"

	ctx = WithAccessToken(ctx, token)
	retrieved := AccessTokenFromContext(ctx)

	assert.Equal(t, token, retrieved, "PAT bearer token should be stored and retrievable from context")
}

func TestBearerTokenPropagation_OIDCPath(t *testing.T) {
	ctx := context.Background()
	token := "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.example"

	ctx = WithAccessToken(ctx, token)
	retrieved := AccessTokenFromContext(ctx)

	assert.Equal(t, token, retrieved, "OIDC bearer token should be stored and retrievable from context")
}

func TestBearerTokenPropagation_ServiceAccountPath(t *testing.T) {
	ctx := context.Background()
	token := "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.client-credentials"
	clientID := "automation-bot"

	// Service account path sets principal + access token
	principal := &PrincipalContext{
		PrincipalType:    PrincipalServiceAccount,
		PrincipalID:      clientID,
		AuthMethod:       AuthMethodClientCredential,
		KeycloakClientID: &clientID,
	}
	ctx = WithPrincipal(ctx, principal)
	ctx = WithAccessToken(ctx, token)

	// Verify both are retrievable
	retrievedPrincipal := PrincipalFromContext(ctx)
	retrievedToken := AccessTokenFromContext(ctx)

	assert.NotNil(t, retrievedPrincipal)
	assert.Equal(t, PrincipalServiceAccount, retrievedPrincipal.PrincipalType)
	assert.Equal(t, token, retrievedToken, "Service account bearer token should be stored for downstream MCP sessions")
	assert.Nil(t, UserFromContext(ctx), "UserFromContext should be nil for service accounts")
}

func TestBearerTokenPropagation_EmptyWithoutAuth(t *testing.T) {
	ctx := context.Background()
	retrieved := AccessTokenFromContext(ctx)
	assert.Equal(t, "", retrieved, "AccessTokenFromContext should return empty string when no token set")
}

// Mock implementations for full-chain testing

type mockUserStore struct {
	users map[uuid.UUID]*models.User
	subs  map[string]*models.User
}

func (m *mockUserStore) GetByID(ctx context.Context, id uuid.UUID) (*models.User, error) {
	if user, ok := m.users[id]; ok {
		return user, nil
	}
	return nil, nil
}

func (m *mockUserStore) GetBySub(ctx context.Context, sub string) (*models.User, error) {
	if user, ok := m.subs[sub]; ok {
		return user, nil
	}
	return nil, nil
}

func (m *mockUserStore) UpsertFromOIDC(ctx context.Context, sub, email, displayName string) (*models.User, error) {
	user := &models.User{
		ID:          uuid.New(),
		Subject:     sub,
		Email:       email,
		DisplayName: displayName,
	}
	if m.users == nil {
		m.users = make(map[uuid.UUID]*models.User)
	}
	if m.subs == nil {
		m.subs = make(map[string]*models.User)
	}
	m.users[user.ID] = user
	m.subs[sub] = user
	return user, nil
}

type mockPATValidator struct {
	tokens map[string]struct {
		userID uuid.UUID
		scopes []string
	}
}

func (m *mockPATValidator) Create(ctx context.Context, userID uuid.UUID, name string, scopes []string, expiresAt *time.Time) (*PATWithToken, error) {
	return nil, nil // Unused by middleware
}

func (m *mockPATValidator) ListByUser(ctx context.Context, userID uuid.UUID) ([]*PAT, error) {
	return nil, nil // Unused by middleware
}

func (m *mockPATValidator) Delete(ctx context.Context, id, userID uuid.UUID) error {
	return nil // Unused by middleware
}

func (m *mockPATValidator) ValidateToken(ctx context.Context, token string) (uuid.UUID, []string, error) {
	if entry, ok := m.tokens[token]; ok {
		return entry.userID, entry.scopes, nil
	}
	return uuid.Nil, nil, nil
}

type mockAuthProvider struct {
	bearerIdentities map[string]*BearerIdentity
	userInfos        map[string]*UserInfo
}

func (m *mockAuthProvider) GetLoginURL(ctx context.Context, state string) (string, error) {
	return "", nil
}

func (m *mockAuthProvider) HandleCallback(ctx context.Context, r *http.Request) (*UserInfo, error) {
	return nil, nil
}

func (m *mockAuthProvider) GetLogoutURL(ctx context.Context, r *http.Request) (string, error) {
	return "", nil
}

func (m *mockAuthProvider) ValidateBearerToken(ctx context.Context, token string) (*UserInfo, error) {
	if info, ok := m.userInfos[token]; ok {
		return info, nil
	}
	return nil, assert.AnError
}

func (m *mockAuthProvider) ValidateBearerTokenExtended(ctx context.Context, token string) (*BearerIdentity, error) {
	if identity, ok := m.bearerIdentities[token]; ok {
		return identity, nil
	}
	// Token not found — return error (real OIDC would fail token validation)
	return nil, assert.AnError
}

// Full-chain middleware tests

func TestMiddlewareChain_PATPath(t *testing.T) {
	userID := uuid.New()
	user := &models.User{
		ID:      userID,
		Subject: "auth0|user123",
		Email:   "user@example.com",
	}

	users := &mockUserStore{
		users: map[uuid.UUID]*models.User{userID: user},
	}

	patToken := "cpat_abc123def456"
	pats := &mockPATValidator{
		tokens: map[string]struct {
			userID uuid.UUID
			scopes []string
		}{
			patToken: {userID: userID, scopes: []string{"chat:read", "workspace:write"}},
		},
	}

	sessions := NewSessionStore()
	mw := Middleware(sessions, users, nil, pats, nil)

	var capturedPrincipal *PrincipalContext
	var capturedUser *models.User
	var capturedToken string

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPrincipal = PrincipalFromContext(r.Context())
		capturedUser = UserFromContext(r.Context())
		capturedToken = AccessTokenFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	wrapped := mw(handler)
	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Bearer "+patToken)
	w := httptest.NewRecorder()

	wrapped.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, capturedPrincipal)
	assert.Equal(t, PrincipalUser, capturedPrincipal.PrincipalType)
	assert.Equal(t, AuthMethodPAT, capturedPrincipal.AuthMethod)
	assert.Equal(t, []string{"chat:read", "workspace:write"}, capturedPrincipal.Scopes)
	require.NotNil(t, capturedUser)
	assert.Equal(t, userID, capturedUser.ID)
	assert.Equal(t, patToken, capturedToken)
}

func TestMiddlewareChain_OIDCUserPath(t *testing.T) {
	users := &mockUserStore{}

	bearerToken := "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.user-token"
	authProvider := &mockAuthProvider{
		bearerIdentities: map[string]*BearerIdentity{
			bearerToken: {
				Subject:          "oidc|user456",
				Email:            "oidc@example.com",
				DisplayName:      "OIDC User",
				Groups:           []string{"engineering"},
				IsServiceAccount: false,
			},
		},
	}

	sessions := NewSessionStore()
	mw := Middleware(sessions, users, authProvider, nil, nil)

	var capturedPrincipal *PrincipalContext
	var capturedUser *models.User
	var capturedToken string

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPrincipal = PrincipalFromContext(r.Context())
		capturedUser = UserFromContext(r.Context())
		capturedToken = AccessTokenFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	wrapped := mw(handler)
	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Bearer "+bearerToken)
	w := httptest.NewRecorder()

	wrapped.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, capturedPrincipal)
	assert.Equal(t, PrincipalUser, capturedPrincipal.PrincipalType)
	assert.Equal(t, AuthMethodOIDCBearer, capturedPrincipal.AuthMethod)
	require.NotNil(t, capturedUser)
	assert.Equal(t, "oidc|user456", capturedUser.Subject)
	assert.Equal(t, "engineering", capturedUser.Groups[0])
	assert.Equal(t, bearerToken, capturedToken)
}

func TestMiddlewareChain_OIDCServiceAccountPath(t *testing.T) {
	users := &mockUserStore{}

	bearerToken := "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.service-account-token"
	clientID := "automation-bot"
	subjectUUID := uuid.New()
	authProvider := &mockAuthProvider{
		bearerIdentities: map[string]*BearerIdentity{
			bearerToken: {
				Subject:          subjectUUID.String(),
				ClientID:         clientID,
				IsServiceAccount: true,
			},
		},
	}

	sessions := NewSessionStore()
	mw := Middleware(sessions, users, authProvider, nil, nil)

	var capturedPrincipal *PrincipalContext
	var capturedUser *models.User
	var capturedToken string

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPrincipal = PrincipalFromContext(r.Context())
		capturedUser = UserFromContext(r.Context())
		capturedToken = AccessTokenFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	wrapped := mw(handler)
	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Bearer "+bearerToken)
	w := httptest.NewRecorder()

	wrapped.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, capturedPrincipal)
	assert.Equal(t, PrincipalServiceAccount, capturedPrincipal.PrincipalType)
	assert.Equal(t, AuthMethodClientCredential, capturedPrincipal.AuthMethod)
	assert.Equal(t, clientID, capturedPrincipal.PrincipalID)
	assert.Nil(t, capturedUser, "UserFromContext should be nil for service accounts")
	assert.Equal(t, bearerToken, capturedToken)
}

type mockFallbackProvider struct {
	userInfos map[string]*UserInfo
}

func (m *mockFallbackProvider) GetLoginURL(ctx context.Context, state string) (string, error) {
	return "", nil
}

func (m *mockFallbackProvider) HandleCallback(ctx context.Context, r *http.Request) (*UserInfo, error) {
	return nil, nil
}

func (m *mockFallbackProvider) GetLogoutURL(ctx context.Context, r *http.Request) (string, error) {
	return "", nil
}

func (m *mockFallbackProvider) ValidateBearerToken(ctx context.Context, token string) (*UserInfo, error) {
	if info, ok := m.userInfos[token]; ok {
		return info, nil
	}
	return nil, assert.AnError
}

// mockFallbackProvider does NOT implement ExtendedValidator — forces fallback path

func TestMiddlewareChain_OIDCFallbackPath(t *testing.T) {
	users := &mockUserStore{}

	bearerToken := "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.fallback-token"
	authProvider := &mockFallbackProvider{
		userInfos: map[string]*UserInfo{
			bearerToken: {
				Subject:     "oidc|fallback789",
				Email:       "fallback@example.com",
				DisplayName: "Fallback User",
				Groups:      []string{"qa"},
			},
		},
	}

	sessions := NewSessionStore()
	mw := Middleware(sessions, users, authProvider, nil, nil)

	var capturedPrincipal *PrincipalContext
	var capturedToken string

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPrincipal = PrincipalFromContext(r.Context())
		capturedToken = AccessTokenFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	wrapped := mw(handler)
	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Bearer "+bearerToken)
	w := httptest.NewRecorder()

	wrapped.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, capturedPrincipal)
	assert.Equal(t, PrincipalUser, capturedPrincipal.PrincipalType)
	assert.Equal(t, AuthMethodOIDCBearer, capturedPrincipal.AuthMethod)
	assert.Equal(t, bearerToken, capturedToken)
}

func TestMiddlewareChain_InvalidBearer(t *testing.T) {
	users := &mockUserStore{}
	authProvider := &mockAuthProvider{
		bearerIdentities: map[string]*BearerIdentity{},
		userInfos:        map[string]*UserInfo{},
	}

	sessions := NewSessionStore()
	mw := Middleware(sessions, users, authProvider, nil, nil)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	wrapped := mw(handler)
	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Bearer invalid-token")
	w := httptest.NewRecorder()

	wrapped.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

// Test: Service account with valid UUID subject sets ServiceAccountID
func TestMiddleware_ServiceAccountUUIDSubject(t *testing.T) {
	users := &mockUserStore{}

	bearerToken := "test-sa-token-uuid"
	subjectUUID := uuid.New()
	clientID := "automation-service"
	authProvider := &mockAuthProvider{
		bearerIdentities: map[string]*BearerIdentity{
			bearerToken: {
				Subject:          subjectUUID.String(),
				ClientID:         clientID,
				IsServiceAccount: true,
			},
		},
	}

	sessions := NewSessionStore()
	mw := Middleware(sessions, users, authProvider, nil, nil)

	var capturedPrincipal *PrincipalContext

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPrincipal = PrincipalFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	wrapped := mw(handler)
	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Bearer "+bearerToken)
	w := httptest.NewRecorder()

	wrapped.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, capturedPrincipal)
	assert.Equal(t, PrincipalServiceAccount, capturedPrincipal.PrincipalType)
	require.NotNil(t, capturedPrincipal.ServiceAccountID, "ServiceAccountID should be set from Subject UUID")
	assert.Equal(t, subjectUUID, *capturedPrincipal.ServiceAccountID)
	assert.Equal(t, clientID, capturedPrincipal.PrincipalID)
}

// Test: Service account with non-UUID subject returns 401
func TestMiddleware_ServiceAccountNonUUIDSubjectRejects(t *testing.T) {
	users := &mockUserStore{}

	bearerToken := "test-sa-token-invalid"
	clientID := "broken-service"
	authProvider := &mockAuthProvider{
		bearerIdentities: map[string]*BearerIdentity{
			bearerToken: {
				Subject:          "sa|not-a-uuid",
				ClientID:         clientID,
				IsServiceAccount: true,
			},
		},
	}

	sessions := NewSessionStore()
	mw := Middleware(sessions, users, authProvider, nil, nil)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("handler should not be called when SA has non-UUID subject")
	})

	wrapped := mw(handler)
	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Bearer "+bearerToken)
	w := httptest.NewRecorder()

	wrapped.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code, "should reject non-UUID service account subject")

	// Check response body for error code
	var resp map[string]interface{}
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	require.NoError(t, err, "response body should be valid JSON")
	require.NotNil(t, resp["error"], "response should have error field")
	errorDetail := resp["error"].(map[string]interface{})
	assert.Equal(t, "INVALID_SA_IDENTITY", errorDetail["code"], "should return INVALID_SA_IDENTITY error code")
}

func TestMiddlewareChain_SessionPath_StepUpSession(t *testing.T) {
	authTime := time.Unix(1000, 0)
	acr := "1"

	sessions := NewSessionStore()
	sessionData := &SessionData{
		UserSub:     "auth0|user123",
		Email:       "user@example.com",
		DisplayName: "Test User",
		Groups:      []string{"engineering"},
		AuthTime:    authTime,
		Acr:         acr,
	}
	createdSessionID, err := sessions.Create(context.Background(), sessionData)
	require.NoError(t, err)

	user := &models.User{
		ID:          uuid.New(),
		Subject:     "auth0|user123",
		Email:       "user@example.com",
		DisplayName: "Test User",
		Groups:      []string{"engineering"},
	}

	users := &mockUserStore{
		users: map[uuid.UUID]*models.User{user.ID: user},
		subs:  map[string]*models.User{"auth0|user123": user},
	}

	mw := Middleware(sessions, users, nil, nil, nil)

	var capturedStepUp *StepUpSession

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedStepUp = StepUpSessionFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	wrapped := mw(handler)
	req := httptest.NewRequest("GET", "/test", nil)
	req.AddCookie(&http.Cookie{
		Name:  "chatplatform_session",
		Value: createdSessionID,
	})
	w := httptest.NewRecorder()

	wrapped.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, capturedStepUp, "StepUpSessionFromContext should not be nil for session auth")
	assert.Equal(t, createdSessionID, capturedStepUp.ID)
	assert.Equal(t, "auth0|user123", capturedStepUp.UserSub)
	assert.Equal(t, acr, capturedStepUp.Acr)
	assert.Equal(t, int64(1000), capturedStepUp.AuthTime.Unix())
}

func TestMiddlewareChain_PATPath_NoStepUpSession(t *testing.T) {
	userID := uuid.New()
	user := &models.User{
		ID:      userID,
		Subject: "auth0|user123",
		Email:   "user@example.com",
	}

	users := &mockUserStore{
		users: map[uuid.UUID]*models.User{userID: user},
	}

	patToken := "cpat_abc123def456"
	pats := &mockPATValidator{
		tokens: map[string]struct {
			userID uuid.UUID
			scopes []string
		}{
			patToken: {userID: userID, scopes: []string{"chat:read"}},
		},
	}

	sessions := NewSessionStore()
	mw := Middleware(sessions, users, nil, pats, nil)

	var capturedStepUp *StepUpSession

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedStepUp = StepUpSessionFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	wrapped := mw(handler)
	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Bearer "+patToken)
	w := httptest.NewRecorder()

	wrapped.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Nil(t, capturedStepUp, "StepUpSessionFromContext should be nil for PAT auth")
}
