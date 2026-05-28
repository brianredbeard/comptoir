package router

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// mockBudgetLookup for testing
type mockBudgetLookup struct {
	deploymentBudgets map[uuid.UUID]*BudgetState
	providerBudgets   map[uuid.UUID]*BudgetState
	err               error
}

func (m *mockBudgetLookup) GetDeploymentBudget(_ context.Context, deploymentID uuid.UUID) (*BudgetState, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.deploymentBudgets[deploymentID], nil
}

func (m *mockBudgetLookup) GetProviderBudgetByID(_ context.Context, providerID uuid.UUID) (*BudgetState, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.providerBudgets[providerID], nil
}

func TestBudgetCandidateFilter_UnderBudget(t *testing.T) {
	lookup := &mockBudgetLookup{
		deploymentBudgets: map[uuid.UUID]*BudgetState{},
		providerBudgets:   map[uuid.UUID]*BudgetState{},
	}

	filter := NewBudgetCandidateFilter(lookup)

	deploymentID := uuid.New()
	providerID := uuid.New()

	candidates := []core.Deployment{
		{
			ID:           deploymentID,
			ProviderID:   providerID,
			ProviderName: "openai",
			ModelID:      "gpt-4o",
		},
	}

	result, err := filter.Filter(context.Background(), candidates)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result) != 1 {
		t.Errorf("expected 1 candidate, got %d", len(result))
	}
}

func TestBudgetCandidateFilter_ProviderOverBudget_Fallback(t *testing.T) {
	providerID := uuid.New()

	lookup := &mockBudgetLookup{
		providerBudgets: map[uuid.UUID]*BudgetState{
			providerID: {
				LimitUSD:           100.0,
				CurrentSpend:       150.0,
				Exceeded:           true,
				OverBudgetBehavior: "fallback",
			},
		},
	}

	filter := NewBudgetCandidateFilter(lookup)

	candidates := []core.Deployment{
		{
			ID:           uuid.New(),
			ProviderID:   providerID,
			ProviderName: "openai",
			ModelID:      "gpt-4o",
		},
	}

	result, traced, err := filter.FilterWithTrace(context.Background(), candidates)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result) != 0 {
		t.Errorf("expected 0 candidates (filtered), got %d", len(result))
	}

	if len(traced) != 1 {
		t.Fatalf("expected 1 filtered candidate trace, got %d", len(traced))
	}

	if traced[0].FilterName != "budget" {
		t.Errorf("FilterName = %q, want %q", traced[0].FilterName, "budget")
	}
	if traced[0].Reason != "budget_exceeded" {
		t.Errorf("Reason = %q, want %q", traced[0].Reason, "budget_exceeded")
	}
}

func TestBudgetCandidateFilter_ProviderOverBudget_Fail(t *testing.T) {
	providerID := uuid.New()

	lookup := &mockBudgetLookup{
		providerBudgets: map[uuid.UUID]*BudgetState{
			providerID: {
				LimitUSD:           100.0,
				CurrentSpend:       150.0,
				Exceeded:           true,
				OverBudgetBehavior: "fail",
			},
		},
	}

	filter := NewBudgetCandidateFilter(lookup)

	candidates := []core.Deployment{
		{
			ID:           uuid.New(),
			ProviderID:   providerID,
			ProviderName: "openai",
			ModelID:      "gpt-4o",
		},
	}

	_, err := filter.Filter(context.Background(), candidates)
	if err == nil {
		t.Fatal("expected error from fail behavior, got nil")
	}

	// Should be a budget error
	if !errors.Is(err, core.ErrBudgetExceeded) {
		t.Errorf("expected ErrBudgetExceeded, got %v", err)
	}
}

func TestBudgetCandidateFilter_DeploymentOverBudget_Fallback(t *testing.T) {
	deploymentID := uuid.New()

	lookup := &mockBudgetLookup{
		deploymentBudgets: map[uuid.UUID]*BudgetState{
			deploymentID: {
				LimitUSD:           50.0,
				CurrentSpend:       75.0,
				Exceeded:           true,
				OverBudgetBehavior: "fallback",
			},
		},
	}

	filter := NewBudgetCandidateFilter(lookup)

	candidates := []core.Deployment{
		{
			ID:           deploymentID,
			ProviderID:   uuid.New(),
			ProviderName: "gemini",
			ModelID:      "models/gemini-2.5-flash",
		},
	}

	result, err := filter.Filter(context.Background(), candidates)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result) != 0 {
		t.Errorf("expected 0 candidates (filtered by deployment budget), got %d", len(result))
	}
}

func TestBudgetCandidateFilter_MixedBudgets(t *testing.T) {
	deployment1ID := uuid.New()
	deployment2ID := uuid.New()
	provider1ID := uuid.New()
	provider2ID := uuid.New()

	lookup := &mockBudgetLookup{
		deploymentBudgets: map[uuid.UUID]*BudgetState{
			deployment1ID: {
				LimitUSD:           100.0,
				CurrentSpend:       150.0,
				Exceeded:           true,
				OverBudgetBehavior: "fallback",
			},
		},
		providerBudgets: map[uuid.UUID]*BudgetState{
			provider1ID: {
				LimitUSD:           1000.0,
				CurrentSpend:       500.0,
				Exceeded:           false,
				OverBudgetBehavior: "fallback",
			},
		},
	}

	filter := NewBudgetCandidateFilter(lookup)

	candidates := []core.Deployment{
		{
			ID:           deployment1ID,
			ProviderID:   provider1ID,
			ProviderName: "openai",
			ModelID:      "gpt-4o",
		},
		{
			ID:           deployment2ID,
			ProviderID:   provider2ID,
			ProviderName: "gemini",
			ModelID:      "models/gemini-2.5-flash",
		},
	}

	result, err := filter.Filter(context.Background(), candidates)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// deployment1 should be filtered (over budget), deployment2 should pass
	if len(result) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(result))
	}

	if result[0].ID != deployment2ID {
		t.Errorf("expected deployment2 to survive, got deployment %s", result[0].ID)
	}
}
