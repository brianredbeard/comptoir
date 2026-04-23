package agents

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandleAgentCardDiscovery_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	wsID := uuid.New()
	ifID := uuid.New()
	bpvID := uuid.New()

	// Mock ListPublicInterfaces
	rows := pgxmock.NewRows([]string{
		"id", "workspace_id", "blueprint_version_id", "slug", "name", "description",
		"status", "invocation_mode", "auth_policy", "exposure_policy",
		"input_schema", "output_schema", "a2a_overrides", "created_at", "updated_at",
		"blueprint_name", "blueprint_slug", "version_string", "workspace_name",
	}).AddRow(
		ifID, wsID, bpvID, "my-agent", "My Agent", "Agent description",
		"active", "sync", nil, "public_internal",
		json.RawMessage(`{"type":"object"}`), nil, nil, time.Now(), time.Now(),
		"Blueprint", "bp-slug", "1.0.0", "Workspace",
	)

	mock.ExpectQuery("SELECT (.+) FROM workspace_interfaces").
		WillReturnRows(rows)

	// Create chi router with the discovery handler
	r := chi.NewRouter()
	r.Get("/.well-known/agent-card.json", HandleAgentCardDiscovery(store))

	req := httptest.NewRequest("GET", "/.well-known/agent-card.json?interface=my-agent&workspace_id="+wsID.String(), nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var card map[string]interface{}
	err = json.Unmarshal(w.Body.Bytes(), &card)
	require.NoError(t, err)
	assert.Equal(t, "My Agent", card["name"])
}

func TestHandleAgentCardDiscovery_MissingParams(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	r := chi.NewRouter()
	r.Get("/.well-known/agent-card.json", HandleAgentCardDiscovery(store))

	// Missing both params
	req := httptest.NewRequest("GET", "/.well-known/agent-card.json", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code) // Returns 404 with hint about required params
}

func TestHandleAgentCardDiscovery_NotFound(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	// Mock returns no rows for ListPublicInterfaces
	mock.ExpectQuery("SELECT").
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "workspace_id", "blueprint_version_id", "slug", "name", "description",
			"status", "invocation_mode", "auth_policy", "exposure_policy",
			"input_schema", "output_schema", "a2a_overrides", "created_at", "updated_at",
			"blueprint_name", "blueprint_slug", "version_string", "workspace_name",
		}))

	r := chi.NewRouter()
	r.Get("/.well-known/agent-card.json", HandleAgentCardDiscovery(store))

	wsID := uuid.New()
	req := httptest.NewRequest("GET", "/.well-known/agent-card.json?interface=nonexistent&workspace_id="+wsID.String(), nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestNewStore(t *testing.T) {
	// NewStore just wraps a pool — verify it doesn't panic
	store := NewStore(nil)
	assert.NotNil(t, store)
}
