package aigateway

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v4"
)

func TestDBDeploymentSource_ListCandidates_HappyPath(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	depID := uuid.New()
	providerID := uuid.New()
	rows := pgxmock.NewRows([]string{
		"id", "model_id", "display_name", "is_enabled",
		"cost_per_input_token", "cost_per_output_token", "supports_tools",
		"provider_id", "name", "type",
	}).AddRow(
		depID, "gpt-4o", "GPT-4o", true,
		float64Ptr(0.00001), float64Ptr(0.00003), true,
		providerID, "openai", "openai",
	)

	mock.ExpectQuery("SELECT pm.id").
		WithArgs("gpt-4o", "openai").
		WillReturnRows(rows)

	source := NewDBDeploymentSource(mock)
	candidates, err := source.ListCandidates(context.Background(), "openai", "gpt-4o")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(candidates))
	}
	if candidates[0].ID != depID {
		t.Errorf("expected ID %s, got %s", depID, candidates[0].ID)
	}
	if candidates[0].ProviderName != "openai" {
		t.Errorf("expected provider openai, got %q", candidates[0].ProviderName)
	}
	if candidates[0].ModelID != "gpt-4o" {
		t.Errorf("expected model gpt-4o, got %q", candidates[0].ModelID)
	}
	if candidates[0].CostPerInputToken != 0.00001 {
		t.Errorf("expected input cost 0.00001, got %f", candidates[0].CostPerInputToken)
	}
	if !candidates[0].SupportsTools {
		t.Error("expected SupportsTools true")
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unfulfilled expectations: %v", err)
	}
}

func TestDBDeploymentSource_GeminiModelID(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	depID := uuid.New()
	providerID := uuid.New()
	rows := pgxmock.NewRows([]string{
		"id", "model_id", "display_name", "is_enabled",
		"cost_per_input_token", "cost_per_output_token", "supports_tools",
		"provider_id", "name", "type",
	}).AddRow(
		depID, "models/gemini-2.5-flash", "Gemini 2.5 Flash", true,
		(*float64)(nil), (*float64)(nil), false,
		providerID, "gemini", "gemini",
	)

	// Key assertion: model_id with internal slash is passed correctly
	mock.ExpectQuery("SELECT pm.id").
		WithArgs("models/gemini-2.5-flash", "gemini").
		WillReturnRows(rows)

	source := NewDBDeploymentSource(mock)
	candidates, err := source.ListCandidates(context.Background(), "gemini", "models/gemini-2.5-flash")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(candidates))
	}
	if candidates[0].ModelID != "models/gemini-2.5-flash" {
		t.Errorf("expected model models/gemini-2.5-flash, got %q", candidates[0].ModelID)
	}
	if candidates[0].CostPerInputToken != 0 {
		t.Errorf("expected zero cost for nil, got %f", candidates[0].CostPerInputToken)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unfulfilled expectations: %v", err)
	}
}

func TestDBDeploymentSource_NoResults(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("failed to create mock: %v", err)
	}
	defer mock.Close()

	rows := pgxmock.NewRows([]string{
		"id", "model_id", "display_name", "is_enabled",
		"cost_per_input_token", "cost_per_output_token", "supports_tools",
		"provider_id", "name", "type",
	})

	mock.ExpectQuery("SELECT pm.id").
		WithArgs("nonexistent", "missing").
		WillReturnRows(rows)

	source := NewDBDeploymentSource(mock)
	candidates, err := source.ListCandidates(context.Background(), "missing", "nonexistent")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(candidates) != 0 {
		t.Errorf("expected 0 candidates, got %d", len(candidates))
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unfulfilled expectations: %v", err)
	}
}

func float64Ptr(f float64) *float64 {
	return &f
}
