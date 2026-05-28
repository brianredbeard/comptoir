package catalog

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

func TestResolver_DirectOfferingAlias(t *testing.T) {
	// Alias "gpt-4-openai" maps directly to offering "openai/gpt-4o"
	offerings := []Offering{
		{
			ID:              "123e4567-e89b-12d3-a456-426614174000",
			ProviderName:    "openai",
			UpstreamModelID: "gpt-4o",
			LogicalModelID:  "223e4567-e89b-12d3-a456-426614174000",
		},
	}
	aliases := []Alias{
		{
			Name:       "gpt-4-openai",
			OfferingID: "123e4567-e89b-12d3-a456-426614174000",
		},
	}

	resolver := NewResolver(aliases, offerings)
	result, err := resolver.Resolve(context.Background(), "gpt-4-openai", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.ProviderName != "openai" {
		t.Errorf("expected openai, got %s", result.ProviderName)
	}
	if result.UpstreamModelID != "gpt-4o" {
		t.Errorf("expected gpt-4o, got %s", result.UpstreamModelID)
	}
	if result.IsPassthrough {
		t.Error("expected IsPassthrough=false")
	}
	if result.OfferingID == nil {
		t.Error("expected non-nil OfferingID")
	}
}

func TestResolver_LogicalModelAlias(t *testing.T) {
	// Alias "gpt-4" maps to logical model with single offering
	famUUID := "323e4567-e89b-12d3-a456-426614174000"
	offerings := []Offering{
		{
			ID:              "423e4567-e89b-12d3-a456-426614174000",
			ProviderName:    "openai",
			UpstreamModelID: "gpt-4o",
			LogicalModelID:  famUUID,
		},
	}
	aliases := []Alias{
		{
			Name:           "gpt-4",
			LogicalModelID: famUUID,
		},
	}

	resolver := NewResolver(aliases, offerings)
	result, err := resolver.Resolve(context.Background(), "gpt-4", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.ProviderName != "openai" {
		t.Errorf("expected openai, got %s", result.ProviderName)
	}
	if result.UpstreamModelID != "gpt-4o" {
		t.Errorf("expected gpt-4o, got %s", result.UpstreamModelID)
	}
	if result.IsPassthrough {
		t.Error("expected IsPassthrough=false")
	}
}

func TestResolver_NoMatch_Passthrough(t *testing.T) {
	// Input doesn't match any alias → passthrough
	resolver := NewResolver(nil, nil)
	result, err := resolver.Resolve(context.Background(), "gemini/models/gemini-2.5-flash", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.RawInput != "gemini/models/gemini-2.5-flash" {
		t.Errorf("expected gemini/models/gemini-2.5-flash, got %s", result.RawInput)
	}
	if result.ProviderName != "gemini" {
		t.Errorf("expected gemini, got %s", result.ProviderName)
	}
	if result.UpstreamModelID != "models/gemini-2.5-flash" {
		t.Errorf("expected models/gemini-2.5-flash, got %s", result.UpstreamModelID)
	}
	if !result.IsPassthrough {
		t.Error("expected IsPassthrough=true for passthrough")
	}
}

func TestResolver_EmptyInput(t *testing.T) {
	resolver := NewResolver(nil, nil)
	result, err := resolver.Resolve(context.Background(), "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.RawInput != "" {
		t.Errorf("expected empty RawInput, got %s", result.RawInput)
	}
	if !result.IsPassthrough {
		t.Error("expected IsPassthrough=true")
	}
}

func TestResolver_LogicalModelNoOfferings(t *testing.T) {
	// Alias maps to logical model but no offerings exist → passthrough original input
	aliases := []Alias{
		{
			Name:           "gpt-4",
			LogicalModelID: "523e4567-e89b-12d3-a456-426614174000",
		},
	}

	resolver := NewResolver(aliases, nil)
	result, err := resolver.Resolve(context.Background(), "gpt-4", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.RawInput != "gpt-4" {
		t.Errorf("expected gpt-4, got %s", result.RawInput)
	}
	if !result.IsPassthrough {
		t.Error("expected IsPassthrough=true when no offerings")
	}
}

func TestResolver_LoadFromCatalog(t *testing.T) {
	famUUID := "623e4567-e89b-12d3-a456-426614174000"
	offUUID := "723e4567-e89b-12d3-a456-426614174000"

	families := []LogicalModel{
		{ID: famUUID, Vendor: "openai", DisplayName: "GPT-4o"},
	}
	offerings := []Offering{
		{
			ID:              offUUID,
			ProviderName:    "openai",
			UpstreamModelID: "gpt-4o",
			LogicalModelID:  famUUID,
			DisplayName:     "GPT-4o",
		},
	}
	aliases := []Alias{
		{Name: "gpt-4-openai", OfferingID: offUUID},
	}

	resolver := &Resolver{}
	resolver.LoadFromCatalog(families, offerings, aliases)

	// Verify alias resolution works after LoadFromCatalog
	result, err := resolver.Resolve(context.Background(), "gpt-4-openai", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.ProviderName != "openai" {
		t.Errorf("expected openai, got %s", result.ProviderName)
	}
	if result.UpstreamModelID != "gpt-4o" {
		t.Errorf("expected gpt-4o, got %s", result.UpstreamModelID)
	}
	if result.IsPassthrough {
		t.Error("expected IsPassthrough=false")
	}
}

func TestResolver_ResolveToResolvedModel_DirectOffering(t *testing.T) {
	famUUID := "823e4567-e89b-12d3-a456-426614174000"
	offUUID := "923e4567-e89b-12d3-a456-426614174000"

	families := []LogicalModel{
		{ID: famUUID, Vendor: "openai", DisplayName: "GPT-4o"},
	}
	offerings := []Offering{
		{
			ID:              offUUID,
			ProviderName:    "openai",
			UpstreamModelID: "gpt-4o",
			LogicalModelID:  famUUID,
			DisplayName:     "GPT-4o",
		},
	}
	aliases := []Alias{
		{Name: "gpt-4-openai", OfferingID: offUUID},
	}

	resolver := &Resolver{}
	resolver.LoadFromCatalog(families, offerings, aliases)

	resolved, err := resolver.Resolve(context.Background(), "gpt-4-openai", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if resolved.RawInput != "gpt-4-openai" {
		t.Errorf("expected RawInput=gpt-4-openai, got %q", resolved.RawInput)
	}
	if resolved.ProviderName != "openai" {
		t.Errorf("expected ProviderName=openai, got %q", resolved.ProviderName)
	}
	if resolved.UpstreamModelID != "gpt-4o" {
		t.Errorf("expected UpstreamModelID=gpt-4o, got %q", resolved.UpstreamModelID)
	}
	if resolved.OfferingID == nil {
		t.Fatal("expected non-nil OfferingID")
	}
	if resolved.FamilyID == nil {
		t.Fatal("expected non-nil FamilyID (from offering's LogicalModelID)")
	}
	if resolved.IsPassthrough {
		t.Error("expected IsPassthrough=false")
	}
}

func TestResolver_ResolveToResolvedModel_Passthrough(t *testing.T) {
	resolver := &Resolver{}
	resolver.LoadFromCatalog(nil, nil, nil)

	resolved, err := resolver.Resolve(context.Background(), "customProvider/customModel", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if resolved.RawInput != "customProvider/customModel" {
		t.Errorf("expected RawInput=customProvider/customModel, got %q", resolved.RawInput)
	}
	if resolved.ProviderName != "customProvider" {
		t.Errorf("expected ProviderName=customProvider, got %q", resolved.ProviderName)
	}
	if resolved.UpstreamModelID != "customModel" {
		t.Errorf("expected UpstreamModelID=customModel, got %q", resolved.UpstreamModelID)
	}
	if resolved.OfferingID != nil {
		t.Error("expected nil OfferingID for passthrough")
	}
	if resolved.FamilyID != nil {
		t.Error("expected nil FamilyID for passthrough")
	}
	if !resolved.IsPassthrough {
		t.Error("expected IsPassthrough=true")
	}
}

func TestResolver_ResolveToResolvedModel_Ambiguous(t *testing.T) {
	famUUID := "a23e4567-e89b-12d3-a456-426614174000"
	off1UUID := "b23e4567-e89b-12d3-a456-426614174000"
	off2UUID := "c23e4567-e89b-12d3-a456-426614174000"

	families := []LogicalModel{
		{ID: famUUID, Vendor: "openai", DisplayName: "GPT-4o"},
	}
	offerings := []Offering{
		{ID: off1UUID, ProviderName: "openai", UpstreamModelID: "gpt-4o", LogicalModelID: famUUID},
		{ID: off2UUID, ProviderName: "azure-openai", UpstreamModelID: "gpt-4o", LogicalModelID: famUUID},
	}
	aliases := []Alias{
		{Name: "gpt-4o", LogicalModelID: famUUID}, // maps to family with 2 offerings
	}

	resolver := &Resolver{}
	resolver.LoadFromCatalog(families, offerings, aliases)

	_, err := resolver.Resolve(context.Background(), "gpt-4o", nil)
	if err == nil {
		t.Fatal("expected error for ambiguous alias")
	}
	if !errors.Is(err, core.ErrAliasAmbiguous) {
		t.Errorf("expected ErrAliasAmbiguous, got %v", err)
	}
}

func TestResolver_WorkspaceAliasShadowing(t *testing.T) {
	famUUID := "d23e4567-e89b-12d3-a456-426614174000"
	off1UUID := "e23e4567-e89b-12d3-a456-426614174000"
	off2UUID := "f23e4567-e89b-12d3-a456-426614174000"
	wsUUID := uuid.MustParse("123e4567-e89b-12d3-a456-426614174999")

	families := []LogicalModel{
		{ID: famUUID, Vendor: "openai", DisplayName: "GPT-4o"},
	}
	offerings := []Offering{
		{ID: off1UUID, ProviderName: "openai", UpstreamModelID: "gpt-4o", LogicalModelID: famUUID, DisplayName: "GPT-4o"},
		{ID: off2UUID, ProviderName: "azure-openai", UpstreamModelID: "gpt-4o", LogicalModelID: famUUID, DisplayName: "GPT-4o (Azure)"},
	}
	aliases := []Alias{
		{Name: "gpt-4o", LogicalModelID: famUUID, WorkspaceID: nil},      // global alias → family (ambiguous: 2 offerings)
		{Name: "gpt-4o", OfferingID: off2UUID, WorkspaceID: &wsUUID}, // workspace-scoped alias shadows global
	}

	resolver := &Resolver{}
	resolver.LoadFromCatalog(families, offerings, aliases)

	// Without workspace context → ambiguous (global alias points to family with 2 offerings)
	_, err := resolver.Resolve(context.Background(), "gpt-4o", nil)
	if err == nil {
		t.Fatal("expected error for ambiguous alias without workspace")
	}
	if !errors.Is(err, core.ErrAliasAmbiguous) {
		t.Errorf("expected ErrAliasAmbiguous, got %v", err)
	}

	// With workspace context → workspace alias shadows global, resolves to off2
	resolved, err := resolver.Resolve(context.Background(), "gpt-4o", &wsUUID)
	if err != nil {
		t.Fatalf("unexpected error with workspace alias: %v", err)
	}

	if resolved.ProviderName != "azure-openai" {
		t.Errorf("expected azure-openai (workspace alias), got %q", resolved.ProviderName)
	}
	offeringID, _ := uuid.Parse(off2UUID)
	if resolved.OfferingID == nil || *resolved.OfferingID != offeringID {
		t.Error("expected workspace alias offering ID")
	}
}
