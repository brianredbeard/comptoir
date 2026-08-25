package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeSAResolver stubs the service-account registry lookup.
type fakeSAResolver struct {
	rec *auth.ServiceAccountRecord
	err error
}

func (f *fakeSAResolver) GetByClientID(_ context.Context, _ string) (*auth.ServiceAccountRecord, error) {
	return f.rec, f.err
}

// memVault is an in-memory VaultClient for gateway-key creation.
type memVault struct {
	m map[string]map[string]interface{}
}

func (v *memVault) GetSecret(p string) (map[string]interface{}, error) { return v.m[p], nil }
func (v *memVault) SetSecret(p string, d map[string]interface{}) error {
	if v.m == nil {
		v.m = map[string]map[string]interface{}{}
	}
	v.m[p] = d
	return nil
}

// TestSeedGatewayKeyTuples_ServiceAccountOwner proves an SA-owned key seeds the
// owner tuple with a service_account subject (not a user).
func TestSeedGatewayKeyTuples_ServiceAccountOwner(t *testing.T) {
	checker := &recordingChecker{}
	h := &Handler{checker: checker}

	keyID, wsID, saID := uuid.New(), uuid.New(), uuid.New()
	if err := h.seedGatewayKeyTuples(context.Background(), keyID, wsID, "service_account", saID.String()); err != nil {
		t.Fatalf("seedGatewayKeyTuples: %v", err)
	}

	if len(checker.writes) != 2 {
		t.Fatalf("expected 2 tuples (workspace + owner), got %d: %+v", len(checker.writes), checker.writes)
	}
	var owner *struct {
		st, sid string
	}
	for _, u := range checker.writes {
		if u.Relation == "owner" {
			owner = &struct{ st, sid string }{u.SubjectType, u.SubjectID}
		}
	}
	require.NotNil(t, owner, "expected an owner tuple")
	assert.Equal(t, "service_account", owner.st)
	assert.Equal(t, saID.String(), owner.sid)
}

// TestSeedGatewayKeyTuples_UserOwner is the regression guard for the original
// user-owned path after generalizing the signature.
func TestSeedGatewayKeyTuples_UserOwner(t *testing.T) {
	checker := &recordingChecker{}
	h := &Handler{checker: checker}

	keyID, wsID, userID := uuid.New(), uuid.New(), uuid.New()
	if err := h.seedGatewayKeyTuples(context.Background(), keyID, wsID, "user", userID.String()); err != nil {
		t.Fatalf("seedGatewayKeyTuples: %v", err)
	}
	for _, u := range checker.writes {
		if u.Relation == "owner" {
			assert.Equal(t, "user", u.SubjectType)
			assert.Equal(t, userID.String(), u.SubjectID)
		}
	}
}

// TestHandleCreateGatewayKey_SAKeysDisabled: a service_account_client_id request
// with no resolver wired is rejected (feature not enabled).
func TestHandleCreateGatewayKey_SAKeysDisabled(t *testing.T) {
	h := &Handler{} // no serviceAccounts resolver
	body, _ := json.Marshal(map[string]interface{}{
		"workspace_id":              uuid.New().String(),
		"name":                      "sa-key",
		"service_account_client_id": "svc-agent",
	})
	req := httptest.NewRequest(http.MethodPost, "/admin/gateway-keys", bytes.NewReader(body))
	req = req.WithContext(auth.WithUser(req.Context(), &models.User{ID: uuid.New(), Email: "admin@example.com"}))
	w := httptest.NewRecorder()
	h.HandleCreateGatewayKey(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code, "body: %s", w.Body.String())
}

// TestHandleCreateGatewayKey_SANotFound: an unknown clientID → 404.
func TestHandleCreateGatewayKey_SANotFound(t *testing.T) {
	storeMock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer storeMock.Close()

	wsID := uuid.New()
	storeMock.ExpectQuery("SELECT EXISTS").
		WithArgs(wsID).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))

	h := &Handler{
		store:           &Store{pool: storeMock},
		serviceAccounts: &fakeSAResolver{err: errors.New("no rows")},
	}
	body, _ := json.Marshal(map[string]interface{}{
		"workspace_id":              wsID.String(),
		"name":                      "sa-key",
		"service_account_client_id": "unknown",
	})
	req := httptest.NewRequest(http.MethodPost, "/admin/gateway-keys", bytes.NewReader(body))
	req = req.WithContext(auth.WithUser(req.Context(), &models.User{ID: uuid.New(), Email: "admin@example.com"}))
	w := httptest.NewRecorder()
	h.HandleCreateGatewayKey(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code, "body: %s", w.Body.String())
}

// TestHandleCreateGatewayKey_SASuccess: minting an SA-owned key resolves the
// clientID, creates the key with the SA owner, and seeds a service_account tuple.
func TestHandleCreateGatewayKey_SASuccess(t *testing.T) {
	storeMock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer storeMock.Close()
	gkMock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer gkMock.Close()

	wsID := uuid.New()
	saID := uuid.New()

	storeMock.ExpectQuery("SELECT EXISTS").
		WithArgs(wsID).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))

	gkMock.ExpectQuery("INSERT INTO gateway_keys").
		WithArgs(pgxmock.AnyArg(), wsID, "sa-key", "", pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"created_at"}).AddRow(time.Now()))

	checker := &recordingChecker{}
	h := &Handler{
		store:           &Store{pool: storeMock},
		gatewayKeyStore: auth.NewGatewayKeyStore(gkMock, &memVault{}, []byte("secret")),
		checker:         checker,
		serviceAccounts: &fakeSAResolver{rec: &auth.ServiceAccountRecord{ID: saID, ClientID: "svc-agent"}},
	}

	body, _ := json.Marshal(map[string]interface{}{
		"workspace_id":              wsID.String(),
		"name":                      "sa-key",
		"service_account_client_id": "svc-agent",
	})
	req := httptest.NewRequest(http.MethodPost, "/admin/gateway-keys", bytes.NewReader(body))
	req = req.WithContext(auth.WithUser(req.Context(), &models.User{ID: uuid.New(), Email: "admin@example.com"}))
	w := httptest.NewRecorder()
	h.HandleCreateGatewayKey(w, req)

	require.Equal(t, http.StatusCreated, w.Code, "body: %s", w.Body.String())

	var out auth.GatewayKeyWithToken
	require.NoError(t, json.NewDecoder(w.Body).Decode(&out))
	require.NotNil(t, out.OwnerServiceAccountID)
	assert.Equal(t, saID, *out.OwnerServiceAccountID)
	assert.Nil(t, out.OwnerUserID)

	// An SA owner tuple was seeded.
	var found bool
	for _, u := range checker.writes {
		if u.Relation == "owner" && u.SubjectType == "service_account" && u.SubjectID == saID.String() {
			found = true
		}
	}
	assert.True(t, found, "expected service_account owner tuple, got %+v", checker.writes)

	require.NoError(t, storeMock.ExpectationsWereMet())
	require.NoError(t, gkMock.ExpectationsWereMet())
}
