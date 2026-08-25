package aigateway

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/redhat/chatplatform/internal/rebac"
)

// spiceDBObjectIDRegex mirrors the ObjectId validation SpiceDB enforces on
// relationship writes. encodeSpiceDBID output must always satisfy it, otherwise
// tuple writes fail with InvalidArgument and the whole gateway bootstrap aborts.
var spiceDBObjectIDRegex = regexp.MustCompile(`^(([a-zA-Z0-9/_|\-=+]{1,})|\*)$`)

func TestEncodeSpiceDBID_MatchesSpiceDBObjectIDRegex(t *testing.T) {
	inputs := []string{
		"openai/gpt-4o",
		"ollama-berstuk/llama3.1:latest", // dot + colon (real ollama model ID)
		"gemini/models/gemini-2.5-flash", // dot
		"ramalama/tinyllama:latest",      // colon
		"Local ramalama/tinyllama",       // space
		"a.b:c d_e",                      // mixed disallowed chars
		"aZ09/_|-=+",                     // includes the escape char literal
		"weird\\id",                      // backslash: NOT in SpiceDB's charset, must be escaped
	}
	for _, in := range inputs {
		enc := encodeSpiceDBID(in)
		if !spiceDBObjectIDRegex.MatchString(enc) {
			t.Errorf("encoded %q = %q does not match SpiceDB ObjectId regex %s", in, enc, spiceDBObjectIDRegex)
		}
	}
}

func TestEncodeSpiceDBID_Reversible(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"simple", "openai/gpt-4o"},
		{"dots", "gemini/models/gemini-2.5-flash"},
		{"colon", "ramalama/tinyllama:latest"},
		{"space", "Local ramalama/tinyllama"},
		{"underscore", "gemini/models/gemini-2_5-flash"},
		{"mixed", "a.b:c d_e"},
		{"empty", ""},
		{"all allowed", "aZ09/_|-=+"},
		{"backslash", "weird\\id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			encoded := encodeSpiceDBID(tt.input)
			decoded := decodeSpiceDBID(encoded)
			if decoded != tt.input {
				t.Errorf("roundtrip failed: %q → %q → %q", tt.input, encoded, decoded)
			}
		})
	}
}

func TestEncodeSpiceDBID_NoAliasing(t *testing.T) {
	// These three distinct IDs must produce distinct encoded values
	ids := []string{
		"gemini/models/gemini-2.5-flash", // dot
		"gemini/models/gemini-2:5-flash", // colon
		"gemini/models/gemini-2_5-flash", // underscore (literal)
	}
	seen := make(map[string]string)
	for _, id := range ids {
		enc := encodeSpiceDBID(id)
		if prev, ok := seen[enc]; ok {
			t.Errorf("aliasing: %q and %q both encode to %q", prev, id, enc)
		}
		seen[enc] = id
	}
}

type mockCheckerForBootstrap struct {
	writtenUpdates       []rebac.RelationshipUpdate
	writeErr             error
	existingRelations    []rebac.Relationship // returned by ReadRelationships
	readRelationshipsErr error                // error from ReadRelationships
}

func (m *mockCheckerForBootstrap) Check(_ context.Context, _ rebac.CheckRequest) (bool, error) {
	return true, nil
}

func (m *mockCheckerForBootstrap) LookupResources(_ context.Context, _ rebac.LookupRequest) (*rebac.LookupResult, error) {
	return nil, nil
}

func (m *mockCheckerForBootstrap) LookupSubjects(_ context.Context, _ rebac.LookupRequest) ([]string, error) {
	return nil, nil
}

func (m *mockCheckerForBootstrap) WriteRelationships(_ context.Context, updates []rebac.RelationshipUpdate) error {
	m.writtenUpdates = append(m.writtenUpdates, updates...)
	return m.writeErr
}

func (m *mockCheckerForBootstrap) ReadRelationships(_ context.Context, _ rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return m.existingRelations, m.readRelationshipsErr
}

func (m *mockCheckerForBootstrap) CheckBulk(_ context.Context, _ []rebac.CheckRequest) ([]bool, error) {
	return nil, errors.New("not implemented")
}

func TestEnsureGatewayTuples_BootstrapsAllResources(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	// Model tuples query — returns 2 distinct models
	modelRows := pgxmock.NewRows([]string{"model_id", "name"}).
		AddRow("gpt-4o", "openai").
		AddRow("models/gemini-2.5-flash", "gemini")
	mock.ExpectQuery("SELECT DISTINCT pm.model_id").WillReturnRows(modelRows)

	// Provider tuples query — returns 2 providers
	providerRows := pgxmock.NewRows([]string{"name"}).
		AddRow("openai").
		AddRow("gemini")
	mock.ExpectQuery("SELECT name FROM model_providers").WillReturnRows(providerRows)

	// Deployment tuples query — returns 2 deployments
	deploymentRows := pgxmock.NewRows([]string{"id", "name"}).
		AddRow("uuid-1", "openai").
		AddRow("uuid-2", "gemini")
	mock.ExpectQuery("SELECT pm.id, mp.name").WillReturnRows(deploymentRows)

	// Workspace tuples query for budget bootstrap — empty
	mock.ExpectQuery("SELECT id FROM workspaces").
		WillReturnRows(pgxmock.NewRows([]string{"id"}))

	checker := &mockCheckerForBootstrap{}

	err = EnsureGatewayTuples(context.Background(), checker, mock, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify resource types were written (model, provider, deployment, gateway_endpoint)
	resourceTypes := make(map[string]int)
	for _, u := range checker.writtenUpdates {
		resourceTypes[u.ResourceType]++
	}

	if resourceTypes["model"] != 2 {
		t.Errorf("expected 2 model tuples, got %d", resourceTypes["model"])
	}
	if resourceTypes["provider"] != 2 {
		t.Errorf("expected 2 provider tuples, got %d", resourceTypes["provider"])
	}
	if resourceTypes["model_deployment"] != 4 { // 2 deployments × 2 relations each
		t.Errorf("expected 4 model_deployment tuples, got %d", resourceTypes["model_deployment"])
	}

	// Verify model tuple structure
	for _, u := range checker.writtenUpdates {
		if u.ResourceType == "model" {
			if u.Relation != "user_access" {
				t.Errorf("model tuple: expected user_access relation, got %q", u.Relation)
			}
			if u.SubjectType != "user" || u.SubjectID != "*" {
				t.Errorf("model tuple: expected user:*, got %s:%s", u.SubjectType, u.SubjectID)
			}
		}
	}

	// Verify model resource IDs are composite format
	var modelIDs []string
	for _, u := range checker.writtenUpdates {
		if u.ResourceType == "model" {
			modelIDs = append(modelIDs, u.ResourceID)
		}
	}
	if len(modelIDs) != 2 {
		t.Fatalf("expected 2 model IDs, got %d", len(modelIDs))
	}
	expected := map[string]bool{"openai/gpt-4o": true, "gemini/models/gemini-2=2e5-flash": true}
	for _, id := range modelIDs {
		if !expected[id] {
			t.Errorf("unexpected model resource ID: %q", id)
		}
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unfulfilled expectations: %v", err)
	}
}

func TestEnsureGatewayTuples_NoEnabledDeployments(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	// All queries return empty results
	mock.ExpectQuery("SELECT DISTINCT pm.model_id").
		WillReturnRows(pgxmock.NewRows([]string{"model_id", "name"}))
	mock.ExpectQuery("SELECT name FROM model_providers").
		WillReturnRows(pgxmock.NewRows([]string{"name"}))
	mock.ExpectQuery("SELECT pm.id, mp.name").
		WillReturnRows(pgxmock.NewRows([]string{"id", "name"}))
	// Workspace query for budget bootstrap — empty
	mock.ExpectQuery("SELECT id FROM workspaces").
		WillReturnRows(pgxmock.NewRows([]string{"id"}))

	checker := &mockCheckerForBootstrap{}

	err = EnsureGatewayTuples(context.Background(), checker, mock, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Expect 8 endpoint tuples (4 endpoints × 2 subject types: user + service_account) + 0 from DB = 8
	if len(checker.writtenUpdates) != 8 {
		t.Errorf("expected 8 writes (endpoints only), got %d", len(checker.writtenUpdates))
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unfulfilled expectations: %v", err)
	}
}

func TestEnsureGatewayTuples_DeploymentProviderRelation(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	mock.ExpectQuery("SELECT DISTINCT pm.model_id").
		WillReturnRows(pgxmock.NewRows([]string{"model_id", "name"}).AddRow("gpt-4o", "openai"))
	mock.ExpectQuery("SELECT name FROM model_providers").
		WillReturnRows(pgxmock.NewRows([]string{"name"}).AddRow("openai"))
	mock.ExpectQuery("SELECT pm.id, mp.name").
		WillReturnRows(pgxmock.NewRows([]string{"id", "name"}).AddRow("deploy-uuid-1", "openai"))
	// Workspace query for budget bootstrap — empty
	mock.ExpectQuery("SELECT id FROM workspaces").
		WillReturnRows(pgxmock.NewRows([]string{"id"}))

	checker := &mockCheckerForBootstrap{}

	err = EnsureGatewayTuples(context.Background(), checker, mock, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify deployment tuples have both provider and user_access relations
	var providerRel, userAccessRel int
	for _, u := range checker.writtenUpdates {
		if u.ResourceType == "model_deployment" {
			switch u.Relation {
			case "provider":
				providerRel++
				if u.SubjectType != "provider" || u.SubjectID != "openai" {
					t.Errorf("expected provider:openai, got %s:%s", u.SubjectType, u.SubjectID)
				}
			case "user_access":
				userAccessRel++
			}
		}
	}
	if providerRel != 1 {
		t.Errorf("expected 1 provider relation, got %d", providerRel)
	}
	if userAccessRel != 1 {
		t.Errorf("expected 1 user_access relation, got %d", userAccessRel)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unfulfilled expectations: %v", err)
	}
}

func TestEnsureEndpointTuples(t *testing.T) {
	checker := &mockCheckerForBootstrap{}

	err := ensureEndpointTuples(context.Background(), checker)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify 8 endpoint tuples written (4 endpoints × 2 subject types: user + service_account)
	if len(checker.writtenUpdates) != 8 {
		t.Errorf("expected 8 updates, got %d", len(checker.writtenUpdates))
	}

	// Verify all are gateway_endpoint#invoker tuples with wildcard access
	for _, update := range checker.writtenUpdates {
		if update.ResourceType != "gateway_endpoint" {
			t.Errorf("expected gateway_endpoint, got %q", update.ResourceType)
		}
		if update.Relation != "invoker" {
			t.Errorf("expected invoker relation, got %q", update.Relation)
		}
		if update.SubjectType != "user" && update.SubjectType != "service_account" {
			t.Errorf("expected user or service_account subject, got %q", update.SubjectType)
		}
		if update.SubjectID != "*" {
			t.Errorf("expected wildcard, got %q", update.SubjectID)
		}
	}
}

func TestEnsureBudgetTuples(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	// Workspaces query returns 2 workspaces
	wsID1 := uuid.New().String()
	wsID2 := uuid.New().String()
	rows := pgxmock.NewRows([]string{"id"}).
		AddRow(wsID1).
		AddRow(wsID2)
	mock.ExpectQuery("SELECT id FROM workspaces").WillReturnRows(rows)

	checker := &mockCheckerForBootstrap{}

	err = ensureBudgetTuples(context.Background(), checker, mock)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Task 10: Now writes 2 relations per workspace (workspace + admin) = 4 updates total
	if len(checker.writtenUpdates) != 4 {
		t.Errorf("expected 4 updates (2 workspaces × 2 relations), got %d", len(checker.writtenUpdates))
	}

	// Verify budget resource IDs and relations
	expectedBudgetIDs := []string{"budget-" + wsID1, "budget-" + wsID2}
	expectedRelations := map[string]bool{"workspace": true, "admin": true}

	for _, update := range checker.writtenUpdates {
		if update.ResourceType != "budget" {
			t.Errorf("expected budget, got %q", update.ResourceType)
		}
		// Resource ID should be one of the two budget IDs
		found := false
		for _, expectedID := range expectedBudgetIDs {
			if update.ResourceID == expectedID {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("unexpected budget ID %s", update.ResourceID)
		}
		// Relation should be workspace or admin
		if !expectedRelations[update.Relation] {
			t.Errorf("unexpected relation %q", update.Relation)
		}
		if update.SubjectType != "workspace" {
			t.Errorf("expected workspace subject type, got %q", update.SubjectType)
		}
		// SubjectID should be the workspace ID itself (not wildcard)
		if update.SubjectID != wsID1 && update.SubjectID != wsID2 {
			t.Errorf("expected workspace ID (%s or %s), got %q", wsID1, wsID2, update.SubjectID)
		}
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unfulfilled expectations: %s", err)
	}
}

func TestEnsureBudgetTuples_NoWorkspaces(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	// Empty result set
	rows := pgxmock.NewRows([]string{"id"})
	mock.ExpectQuery("SELECT id FROM workspaces").WillReturnRows(rows)

	checker := &mockCheckerForBootstrap{}

	err = ensureBudgetTuples(context.Background(), checker, mock)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// No tuples should be written
	if len(checker.writtenUpdates) != 0 {
		t.Errorf("expected 0 updates, got %d", len(checker.writtenUpdates))
	}
}

func TestEnsureToolTuples_NoKnownTools(t *testing.T) {
	checker := &mockCheckerForBootstrap{}

	err := ensureToolTuples(context.Background(), checker, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// No tuples written when no known tools configured
	if len(checker.writtenUpdates) != 0 {
		t.Errorf("expected 0 updates, got %d", len(checker.writtenUpdates))
	}
}

func TestEnsureToolTuples_WithKnownTools(t *testing.T) {
	checker := &mockCheckerForBootstrap{}

	err := ensureToolTuples(context.Background(), checker, []string{"weather_lookup", "calculator"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// 2 tool tuples written (one per known tool)
	if len(checker.writtenUpdates) != 2 {
		t.Errorf("expected 2 updates, got %d", len(checker.writtenUpdates))
	}

	for _, u := range checker.writtenUpdates {
		if u.ResourceType != "tool" {
			t.Errorf("expected tool resource type, got %q", u.ResourceType)
		}
		if u.Relation != "user_access" {
			t.Errorf("expected user_access relation, got %q", u.Relation)
		}
		if u.SubjectID != "*" {
			t.Errorf("expected wildcard, got %q", u.SubjectID)
		}
	}
}

func TestEnsureEndpointTuples_PreExistingSkips(t *testing.T) {
	// When invoker relations already exist, bootstrap should NOT overwrite them
	checker := &mockCheckerForBootstrap{
		existingRelations: []rebac.Relationship{
			{ResourceType: "gateway_endpoint", Relation: "invoker", SubjectType: "user", SubjectID: "specific-user"},
		},
	}

	err := ensureEndpointTuples(context.Background(), checker)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// No writes — existing tuples preserved
	if len(checker.writtenUpdates) != 0 {
		t.Errorf("expected 0 writes when tuples pre-exist, got %d", len(checker.writtenUpdates))
	}
}

func TestEnsureEndpointTuples_ReadErrorSkips(t *testing.T) {
	// When ReadRelationships fails, bootstrap should skip (fail-closed), NOT overwrite
	checker := &mockCheckerForBootstrap{
		readRelationshipsErr: errors.New("spicedb transient error"),
	}

	err := ensureEndpointTuples(context.Background(), checker)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// No writes — fail-closed on read error
	if len(checker.writtenUpdates) != 0 {
		t.Errorf("expected 0 writes on read error (fail-closed), got %d", len(checker.writtenUpdates))
	}
}

func TestEnsureToolTuples_PreExistingSkips(t *testing.T) {
	checker := &mockCheckerForBootstrap{
		existingRelations: []rebac.Relationship{
			{ResourceType: "tool", Relation: "user_access", SubjectType: "user", SubjectID: "specific-user"},
		},
	}

	err := ensureToolTuples(context.Background(), checker, []string{"weather_lookup"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// No writes — existing tuples preserved
	if len(checker.writtenUpdates) != 0 {
		t.Errorf("expected 0 writes when tuples pre-exist, got %d", len(checker.writtenUpdates))
	}
}

func TestEnsureToolTuples_ReadErrorSkips(t *testing.T) {
	checker := &mockCheckerForBootstrap{
		readRelationshipsErr: errors.New("spicedb transient error"),
	}

	err := ensureToolTuples(context.Background(), checker, []string{"weather_lookup"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// No writes — fail-closed on read error
	if len(checker.writtenUpdates) != 0 {
		t.Errorf("expected 0 writes on read error (fail-closed), got %d", len(checker.writtenUpdates))
	}
}

// TestEnsureGuardrailTuples_WritesOnlyWorkspaceRelation guards against the
// regression where an invalid guardrail#admin@workspace tuple was written
// (SpiceDB rejects it; guardrail#manage resolves via workspace->manage anyway).
func TestEnsureGuardrailTuples_WritesOnlyWorkspaceRelation(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	gID := uuid.New().String()
	wsID := uuid.New().String()
	mock.ExpectQuery("SELECT id, workspace_id FROM guardrails").
		WillReturnRows(pgxmock.NewRows([]string{"id", "workspace_id"}).AddRow(gID, wsID))

	checker := &mockCheckerForBootstrap{}
	if err := ensureGuardrailTuples(context.Background(), checker, mock); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(checker.writtenUpdates) != 1 {
		t.Fatalf("expected exactly 1 tuple (workspace only), got %d: %+v", len(checker.writtenUpdates), checker.writtenUpdates)
	}
	u := checker.writtenUpdates[0]
	if u.ResourceType != "guardrail" || u.Relation != "workspace" || u.SubjectType != "workspace" || u.SubjectID != wsID {
		t.Errorf("expected guardrail#workspace@workspace:%s, got %+v", wsID, u)
	}
	for _, w := range checker.writtenUpdates {
		if w.Relation == "admin" && w.SubjectType == "workspace" {
			t.Errorf("must not write invalid admin@workspace tuple: %+v", w)
		}
	}
}
