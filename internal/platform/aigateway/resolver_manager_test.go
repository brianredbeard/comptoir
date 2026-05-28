package aigateway

import (
	"context"
	"testing"

	"github.com/pashagolub/pgxmock/v4"
)

func TestResolverManager_Resolve(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	fam1 := "123e4567-e89b-12d3-a456-426614174001"
	off1 := "223e4567-e89b-12d3-a456-426614174001"

	// Mock BuildResolver calls (families, offerings, aliases)
	familyRows := pgxmock.NewRows([]string{"id", "name", "vendor", "display_name"}).
		AddRow(fam1, "gpt-4o", "openai", "GPT-4o")
	mock.ExpectQuery(`SELECT id, name, vendor, display_name FROM model_families`).
		WillReturnRows(familyRows)

	offeringRows := pgxmock.NewRows([]string{
		"id", "provider_name", "model_id", "display_name", "family_id", "family_name",
	}).AddRow(off1, "openai", "gpt-4o", "GPT-4o", fam1, "gpt-4o")
	mock.ExpectQuery(`SELECT pm.id, mp.name, pm.model_id, pm.display_name, pm.model_family_id, mf.name`).
		WillReturnRows(offeringRows)

	aliasRows := pgxmock.NewRows([]string{"name", "offering_id", "family_id", "workspace_id"}).
		AddRow("gpt-4o", off1, nil, nil)
	mock.ExpectQuery(`SELECT name, offering_id, family_id, workspace_id FROM model_aliases`).
		WillReturnRows(aliasRows)

	adapter := NewCatalogAdapter(mock)
	mgr, err := NewResolverManager(context.Background(), adapter)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Resolve through manager
	resolved, err := mgr.Resolve(context.Background(), "gpt-4o", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if resolved.ProviderName != "openai" {
		t.Errorf("expected openai, got %q", resolved.ProviderName)
	}
	if resolved.UpstreamModelID != "gpt-4o" {
		t.Errorf("expected gpt-4o, got %q", resolved.UpstreamModelID)
	}
	if resolved.IsPassthrough {
		t.Error("expected IsPassthrough=false")
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}

func TestResolverManager_Refresh(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	// First BuildResolver (during NewResolverManager)
	mock.ExpectQuery(`SELECT id, name, vendor, display_name FROM model_families`).
		WillReturnRows(pgxmock.NewRows([]string{"id", "name", "vendor", "display_name"}))
	mock.ExpectQuery(`SELECT pm.id, mp.name, pm.model_id`).
		WillReturnRows(pgxmock.NewRows([]string{"id", "provider_name", "model_id", "display_name", "family_id", "family_name"}))
	mock.ExpectQuery(`SELECT name, offering_id, family_id, workspace_id FROM model_aliases`).
		WillReturnRows(pgxmock.NewRows([]string{"name", "offering_id", "family_id", "workspace_id", "is_default"}))

	// Second BuildResolver (during Refresh)
	mock.ExpectQuery(`SELECT id, name, vendor, display_name FROM model_families`).
		WillReturnRows(pgxmock.NewRows([]string{"id", "name", "vendor", "display_name"}))
	mock.ExpectQuery(`SELECT pm.id, mp.name, pm.model_id`).
		WillReturnRows(pgxmock.NewRows([]string{"id", "provider_name", "model_id", "display_name", "family_id", "family_name"}))
	mock.ExpectQuery(`SELECT name, offering_id, family_id, workspace_id FROM model_aliases`).
		WillReturnRows(pgxmock.NewRows([]string{"name", "offering_id", "family_id", "workspace_id", "is_default"}))

	adapter := NewCatalogAdapter(mock)
	mgr, err := NewResolverManager(context.Background(), adapter)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Refresh should rebuild resolver
	err = mgr.Refresh(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}

func TestResolverManager_ConcurrentResolve(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	// Mock initial BuildResolver
	mock.ExpectQuery(`SELECT id, name, vendor, display_name FROM model_families`).
		WillReturnRows(pgxmock.NewRows([]string{"id", "name", "vendor", "display_name"}))
	mock.ExpectQuery(`SELECT pm.id, mp.name, pm.model_id`).
		WillReturnRows(pgxmock.NewRows([]string{"id", "provider_name", "model_id", "display_name", "family_id", "family_name"}))
	mock.ExpectQuery(`SELECT name, offering_id, family_id, workspace_id FROM model_aliases`).
		WillReturnRows(pgxmock.NewRows([]string{"name", "offering_id", "family_id", "workspace_id", "is_default"}))

	adapter := NewCatalogAdapter(mock)
	mgr, err := NewResolverManager(context.Background(), adapter)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Launch multiple concurrent resolves (no data race)
	done := make(chan bool)
	for i := 0; i < 10; i++ {
		go func() {
			_, _ = mgr.Resolve(context.Background(), "unknown/model", nil)
			done <- true
		}()
	}

	for i := 0; i < 10; i++ {
		<-done
	}

	// No assertion needed — test passes if no data race detected by -race flag
}
