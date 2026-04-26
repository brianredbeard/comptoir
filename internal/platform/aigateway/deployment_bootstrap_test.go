package aigateway

import (
	"context"
	"testing"

	"github.com/pashagolub/pgxmock/v4"
	"github.com/redhat/chatplatform/internal/rebac"
)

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
		"gemini/models/gemini-2.5-flash",  // dot
		"gemini/models/gemini-2:5-flash",  // colon
		"gemini/models/gemini-2_5-flash",  // underscore (literal)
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
	writtenUpdates []rebac.RelationshipUpdate
	writeErr       error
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
	return nil, nil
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

	checker := &mockCheckerForBootstrap{}

	err = EnsureGatewayTuples(context.Background(), checker, mock)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify all three resource types were written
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
	expected := map[string]bool{"openai/gpt-4o": true, "gemini/models/gemini-2~2e5-flash": true}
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

	checker := &mockCheckerForBootstrap{}

	err = EnsureGatewayTuples(context.Background(), checker, mock)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(checker.writtenUpdates) != 0 {
		t.Errorf("expected 0 writes for empty DB, got %d", len(checker.writtenUpdates))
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

	checker := &mockCheckerForBootstrap{}

	err = EnsureGatewayTuples(context.Background(), checker, mock)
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
