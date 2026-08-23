package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type saUpsertCall struct {
	id                  uuid.UUID
	clientID, displayNm string
}

type recordingSAUpserter struct{ calls chan saUpsertCall }

func (r *recordingSAUpserter) Upsert(_ context.Context, id uuid.UUID, clientID, displayName string) error {
	r.calls <- saUpsertCall{id, clientID, displayName}
	return nil
}

// TestMiddlewareChain_ServiceAccountUpsert verifies that a service-account
// bearer request is recorded in the registry on auth (best-effort, async),
// mirroring user upsert-on-login.
func TestMiddlewareChain_ServiceAccountUpsert(t *testing.T) {
	saUUID := uuid.New()
	authProvider := &mockAuthProvider{
		bearerIdentities: map[string]*BearerIdentity{
			"sa-token": {Subject: saUUID.String(), ClientID: "ci-bot", IsServiceAccount: true},
		},
	}
	up := &recordingSAUpserter{calls: make(chan saUpsertCall, 1)}
	mw := Middleware(NewSessionStore(), &mockUserStore{}, authProvider, nil, up)

	var captured *PrincipalContext
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = PrincipalFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Bearer sa-token")
	w := httptest.NewRecorder()

	mw(handler).ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, captured)
	assert.Equal(t, PrincipalServiceAccount, captured.PrincipalType)
	require.NotNil(t, captured.ServiceAccountID)
	assert.Equal(t, saUUID, *captured.ServiceAccountID)

	select {
	case c := <-up.calls:
		assert.Equal(t, saUUID, c.id)
		assert.Equal(t, "ci-bot", c.clientID)
		assert.Equal(t, "ci-bot", c.displayNm, "display falls back to clientID when the token has no name")
	case <-time.After(2 * time.Second):
		t.Fatal("service account upsert was not called")
	}
}
