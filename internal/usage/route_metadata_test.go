package usage

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Phase 8B Task 9: route_metadata must serialize the numeric/boolean fields
// explicitly (no omitempty) so analytics can distinguish false/0 from absent,
// while deployment_id stays omitempty.
func TestRouteMetadata_SerializesExplicitZeroValues(t *testing.T) {
	b, err := json.Marshal(RouteMetadata{})
	require.NoError(t, err)
	s := string(b)

	assert.Contains(t, s, `"fallback_used":false`, "fallback_used must be explicit")
	assert.Contains(t, s, `"retry_count":0`, "retry_count must be explicit")
	assert.Contains(t, s, `"degraded":false`, "degraded must be explicit")
	assert.NotContains(t, s, "deployment_id", "empty deployment_id should be omitted")
}

func TestRouteMetadata_SerializesPopulatedValues(t *testing.T) {
	b, err := json.Marshal(RouteMetadata{
		DeploymentID: "dep-1",
		FallbackUsed: true,
		RetryCount:   2,
		Degraded:     true,
	})
	require.NoError(t, err)
	s := string(b)

	assert.Contains(t, s, `"deployment_id":"dep-1"`)
	assert.Contains(t, s, `"fallback_used":true`)
	assert.Contains(t, s, `"retry_count":2`)
	assert.Contains(t, s, `"degraded":true`)
}

// The serialized route_metadata (with explicit zero values) must reach the
// token_usage INSERT for a user principal.
func TestRecordWithActor_PersistsRouteMetadata_UserPrincipal(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := &Store{pool: mock}

	userID := uuid.New()
	workspaceID := uuid.New()
	providerID := uuid.New()
	deploymentID := uuid.New()
	inputRate := 0.00001
	outputRate := 0.00002

	mock.ExpectQuery("SELECT (.+) FROM provider_models").
		WithArgs("TestProvider", "gpt-4o").
		WillReturnRows(pgxmock.NewRows([]string{"cost_per_input_token", "cost_per_output_token", "id"}).
			AddRow(&inputRate, &outputRate, providerID))

	cc := "CC-1"
	mock.ExpectQuery("SELECT ws.name, COALESCE").
		WithArgs(userID, workspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"name", "cost_center"}).AddRow("WS", &cc))

	// Explicit zero values must be persisted as false/0, not omitted.
	rm := &RouteMetadata{DeploymentID: deploymentID.String(), FallbackUsed: false, RetryCount: 0, Degraded: false}
	expectedJSON, err := json.Marshal(rm)
	require.NoError(t, err)

	mock.ExpectExec("INSERT INTO token_usage").
		WithArgs(
			pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
			pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
			pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
			expectedJSON,      // $18 route_metadata
			&deploymentID,     // $19 deployment_id
			pgxmock.AnyArg(), pgxmock.AnyArg(),
		).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	actor := ActorMetadata{PrincipalType: "user", PrincipalID: userID.String(), AuthMethod: "session"}
	err = store.RecordWithActor(context.Background(), userID, &workspaceID, "TestProvider", "gpt-4o",
		uuid.Nil, uuid.Nil, 10, 20, actor, nil, nil, rm, nil, nil)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

// Service-account usage is now persisted (not log-only): the row must carry a
// NULL user_id and the serialized route_metadata (including degraded=true).
func TestRecordWithActor_PersistsRouteMetadata_ServiceAccountNullUser(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := &Store{pool: mock}

	saID := uuid.New()
	providerID := uuid.New()
	deploymentID := uuid.New()
	inputRate := 0.00001
	outputRate := 0.00002

	mock.ExpectQuery("SELECT (.+) FROM provider_models").
		WithArgs("TestProvider", "gpt-4o").
		WillReturnRows(pgxmock.NewRows([]string{"cost_per_input_token", "cost_per_output_token", "id"}).
			AddRow(&inputRate, &outputRate, providerID))
	// No chargeback query: nil workspace SA path returns minimal metadata inline.

	rm := &RouteMetadata{DeploymentID: deploymentID.String(), FallbackUsed: true, RetryCount: 1, Degraded: true}
	expectedJSON, err := json.Marshal(rm)
	require.NoError(t, err)

	mock.ExpectExec("INSERT INTO token_usage").
		WithArgs(
			(*uuid.UUID)(nil), // $1 user_id must be NULL for SA rows
			pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
			pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
			"service_account", saID.String(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
			expectedJSON,  // $18 route_metadata
			&deploymentID, // $19 deployment_id
			pgxmock.AnyArg(), pgxmock.AnyArg(),
		).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	actor := ActorMetadata{PrincipalType: "service_account", PrincipalID: saID.String(), AuthMethod: "client_credential"}
	err = store.RecordWithActor(context.Background(), saID, nil, "TestProvider", "gpt-4o",
		uuid.Nil, uuid.Nil, 5, 7, actor, nil, nil, rm, nil, nil)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}
