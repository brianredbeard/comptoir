package aigateway

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

func TestCatalogAdapter_ListModels_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	rows := pgxmock.NewRows([]string{"model_id", "display_name", "provider_name"}).
		AddRow("gpt-4o", "GPT-4o", "openai").
		AddRow("models/gemini-2.5-flash", "Gemini 2.5 Flash", "gemini")

	mock.ExpectQuery(`SELECT pm.model_id, pm.display_name, mp.name`).
		WillReturnRows(rows)

	adapter := NewCatalogAdapter(mock)
	models, err := adapter.ListModels(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(models) != 2 {
		t.Fatalf("expected 2 models, got %d", len(models))
	}

	if models[0].ID != "openai/gpt-4o" {
		t.Errorf("expected openai/gpt-4o, got %q", models[0].ID)
	}
	if models[0].Name != "GPT-4o" {
		t.Errorf("expected GPT-4o, got %q", models[0].Name)
	}
	if models[0].Provider != "openai" {
		t.Errorf("expected openai, got %q", models[0].Provider)
	}

	if models[1].ID != "gemini/models/gemini-2.5-flash" {
		t.Errorf("expected gemini/models/gemini-2.5-flash, got %q", models[1].ID)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}

func TestCatalogAdapter_GetModel_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	createdAt := time.Now()
	maxContext := int32(128000)

	rows := pgxmock.NewRows([]string{
		"model_id", "display_name", "supports_tools", "max_context_tokens",
		"created_at", "provider_name", "provider_type",
	}).AddRow(
		"gpt-4o", "GPT-4o", true, maxContext,
		createdAt, "openai", "openai",
	)

	mock.ExpectQuery(`SELECT pm.model_id, pm.display_name, pm.supports_tools, pm.max_context_tokens`).
		WithArgs("gpt-4o", "openai").
		WillReturnRows(rows)

	adapter := NewCatalogAdapter(mock)
	detail, err := adapter.GetModel(context.Background(), "openai/gpt-4o")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if detail.ID != "openai/gpt-4o" {
		t.Errorf("expected openai/gpt-4o, got %q", detail.ID)
	}
	if detail.Name != "GPT-4o" {
		t.Errorf("expected GPT-4o, got %q", detail.Name)
	}
	if detail.Provider != "openai" {
		t.Errorf("expected openai, got %q", detail.Provider)
	}
	if detail.ProviderType != "openai" {
		t.Errorf("expected openai type, got %q", detail.ProviderType)
	}
	if !detail.Capabilities.SupportsTools {
		t.Error("expected SupportsTools=true")
	}
	if detail.Capabilities.MaxContextTokens != 128000 {
		t.Errorf("expected 128000, got %d", detail.Capabilities.MaxContextTokens)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}

func TestCatalogAdapter_GetModel_NullMaxContext(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	createdAt := time.Now()

	rows := pgxmock.NewRows([]string{
		"model_id", "display_name", "supports_tools", "max_context_tokens",
		"created_at", "provider_name", "provider_type",
	}).AddRow(
		"gpt-4o", "GPT-4o", false, nil,
		createdAt, "openai", "openai",
	)

	mock.ExpectQuery(`SELECT pm.model_id`).
		WithArgs("gpt-4o", "openai").
		WillReturnRows(rows)

	adapter := NewCatalogAdapter(mock)
	detail, err := adapter.GetModel(context.Background(), "openai/gpt-4o")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if detail.Capabilities.MaxContextTokens != 0 {
		t.Errorf("expected 0 for NULL max_context_tokens, got %d", detail.Capabilities.MaxContextTokens)
	}
}

func TestCatalogAdapter_GetModel_NotFound(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	mock.ExpectQuery(`SELECT pm.model_id`).
		WithArgs("nonexistent-model", "openai").
		WillReturnError(pgx.ErrNoRows)

	adapter := NewCatalogAdapter(mock)
	_, err = adapter.GetModel(context.Background(), "openai/nonexistent-model")
	if err == nil {
		t.Fatal("expected error for nonexistent model")
	}
	if !errors.Is(err, core.ErrModelNotFound) {
		t.Errorf("expected ErrModelNotFound, got %v", err)
	}
}

func TestCatalogAdapter_GetModel_UnqualifiedModel(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	adapter := NewCatalogAdapter(mock)
	_, err = adapter.GetModel(context.Background(), "gpt-4o")
	if err == nil {
		t.Fatal("expected error for unqualified model")
	}
	if !errors.Is(err, core.ErrModelNotFound) {
		t.Errorf("expected ErrModelNotFound, got %v", err)
	}
}

func TestCatalogAdapter_ListFamilies_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	fam1 := "123e4567-e89b-12d3-a456-426614174001"
	fam2 := "123e4567-e89b-12d3-a456-426614174002"

	rows := pgxmock.NewRows([]string{"id", "name", "vendor", "display_name"}).
		AddRow(fam1, "gpt-4o", "openai", "GPT-4o").
		AddRow(fam2, "claude-sonnet-4", "anthropic", "Claude Sonnet 4")

	mock.ExpectQuery(`SELECT id, name, vendor, display_name FROM model_families`).
		WillReturnRows(rows)

	adapter := NewCatalogAdapter(mock)
	families, err := adapter.ListFamilies(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(families) != 2 {
		t.Fatalf("expected 2 families, got %d", len(families))
	}

	if families[0].ID != fam1 {
		t.Errorf("expected %s, got %q", fam1, families[0].ID)
	}
	if families[0].Vendor != "openai" {
		t.Errorf("expected openai, got %q", families[0].Vendor)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}

func TestCatalogAdapter_ListAliases_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	rows := pgxmock.NewRows([]string{"name", "offering_id", "family_id", "workspace_id"}).
		AddRow("gpt-4o", "off-1", nil, nil).            // alias → offering, global
		AddRow("fast-model", nil, "fam-1", nil)         // alias → family, global

	mock.ExpectQuery(`SELECT name, offering_id, family_id, workspace_id FROM model_aliases`).
		WillReturnRows(rows)

	adapter := NewCatalogAdapter(mock)
	aliases, err := adapter.ListAliases(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(aliases) != 2 {
		t.Fatalf("expected 2 aliases, got %d", len(aliases))
	}

	if aliases[0].Name != "gpt-4o" {
		t.Errorf("expected gpt-4o, got %q", aliases[0].Name)
	}
	if aliases[0].OfferingID != "off-1" {
		t.Errorf("expected off-1, got %q", aliases[0].OfferingID)
	}
	if aliases[0].LogicalModelID != "" {
		t.Errorf("expected empty LogicalModelID, got %q", aliases[0].LogicalModelID)
	}

	if aliases[1].LogicalModelID != "fam-1" {
		t.Errorf("expected fam-1, got %q", aliases[1].LogicalModelID)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}

func TestCatalogAdapter_ListOfferings_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	off1 := "223e4567-e89b-12d3-a456-426614174001"
	off2 := "223e4567-e89b-12d3-a456-426614174002"
	fam1 := "323e4567-e89b-12d3-a456-426614174001"

	rows := pgxmock.NewRows([]string{
		"id", "provider_name", "model_id", "display_name", "family_id", "family_name",
	}).
		AddRow(off1, "openai", "gpt-4o", "GPT-4o", fam1, "gpt-4o").
		AddRow(off2, "azure-openai", "gpt-4o", "GPT-4o (Azure)", fam1, "gpt-4o")

	mock.ExpectQuery(`SELECT pm.id, mp.name, pm.model_id, pm.display_name, pm.model_family_id, mf.name`).
		WillReturnRows(rows)

	adapter := NewCatalogAdapter(mock)
	offerings, err := adapter.ListOfferings(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(offerings) != 2 {
		t.Fatalf("expected 2 offerings, got %d", len(offerings))
	}

	if offerings[0].ID != off1 {
		t.Errorf("expected %s, got %q", off1, offerings[0].ID)
	}
	if offerings[0].ProviderName != "openai" {
		t.Errorf("expected openai, got %q", offerings[0].ProviderName)
	}
	if offerings[0].UpstreamModelID != "gpt-4o" {
		t.Errorf("expected gpt-4o, got %q", offerings[0].UpstreamModelID)
	}
	if offerings[0].LogicalModelID != fam1 {
		t.Errorf("expected %s, got %q", fam1, offerings[0].LogicalModelID)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}

func TestCatalogAdapter_BuildResolver(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	fam1 := "123e4567-e89b-12d3-a456-426614174001"
	off1 := "223e4567-e89b-12d3-a456-426614174001"

	// Expect ListFamilies
	familyRows := pgxmock.NewRows([]string{"id", "name", "vendor", "display_name"}).
		AddRow(fam1, "gpt-4o", "openai", "GPT-4o")
	mock.ExpectQuery(`SELECT id, name, vendor, display_name FROM model_families`).
		WillReturnRows(familyRows)

	// Expect ListOfferings
	offeringRows := pgxmock.NewRows([]string{
		"id", "provider_name", "model_id", "display_name", "family_id", "family_name",
	}).AddRow(off1, "openai", "gpt-4o", "GPT-4o", fam1, "gpt-4o")
	mock.ExpectQuery(`SELECT pm.id, mp.name, pm.model_id, pm.display_name, pm.model_family_id, mf.name`).
		WillReturnRows(offeringRows)

	// Expect ListAliases
	aliasRows := pgxmock.NewRows([]string{"name", "offering_id", "family_id", "workspace_id"}).
		AddRow("gpt-4o", off1, nil, nil)
	mock.ExpectQuery(`SELECT name, offering_id, family_id, workspace_id FROM model_aliases`).
		WillReturnRows(aliasRows)

	adapter := NewCatalogAdapter(mock)
	resolver, err := adapter.BuildResolver(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if resolver == nil {
		t.Fatal("expected non-nil resolver")
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}
