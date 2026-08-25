package catalog

import (
	"context"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// Resolver maps client-facing aliases to composite model IDs (provider/model format).
// Resolution rules:
// 1. Exact alias match to offering → return offering's composite ID
// 2. Exact alias match to logical model → return first offering for that model
// 3. No match → passthrough (return input unchanged)
//
// Not wired to request path in this phase — standalone testable component.
type Resolver struct {
	globalAliases      map[string]Alias               // global aliases (WorkspaceID = nil)
	workspaceAliases   map[uuid.UUID]map[string]Alias // workspace-scoped aliases by workspace ID
	offeringByID       map[string]Offering
	offeringsByLogical map[string][]Offering
	familiesByID       map[string]LogicalModel
}

// ResolvedAlias contains the result of alias resolution.
type ResolvedAlias struct {
	CompositeID string // provider/model format (e.g., "openai/gpt-4o")
	Resolved    bool   // true if alias matched, false if passthrough
	OfferingID  string // offering ID if resolved to an offering
}

// NewResolver creates a Resolver from aliases and offerings.
func NewResolver(aliases []Alias, offerings []Offering) *Resolver {
	r := &Resolver{
		globalAliases:      make(map[string]Alias),
		workspaceAliases:   make(map[uuid.UUID]map[string]Alias),
		offeringByID:       make(map[string]Offering),
		offeringsByLogical: make(map[string][]Offering),
	}

	for _, alias := range aliases {
		if alias.WorkspaceID == nil {
			r.globalAliases[alias.Name] = alias
		} else {
			if r.workspaceAliases[*alias.WorkspaceID] == nil {
				r.workspaceAliases[*alias.WorkspaceID] = make(map[string]Alias)
			}
			r.workspaceAliases[*alias.WorkspaceID][alias.Name] = alias
		}
	}

	for _, offering := range offerings {
		r.offeringByID[offering.ID] = offering
		r.offeringsByLogical[offering.LogicalModelID] = append(
			r.offeringsByLogical[offering.LogicalModelID],
			offering,
		)
	}

	return r
}

// LoadFromCatalog populates the resolver's internal maps from catalog data loaded by the adapter.
// This method allows the resolver to be initialized from DB data at startup.
// Organizes aliases by scope (global vs workspace-specific) for workspace-aware resolution.
func (r *Resolver) LoadFromCatalog(families []LogicalModel, offerings []Offering, aliases []Alias) {
	r.globalAliases = make(map[string]Alias)
	r.workspaceAliases = make(map[uuid.UUID]map[string]Alias)
	r.offeringByID = make(map[string]Offering, len(offerings))
	r.offeringsByLogical = make(map[string][]Offering)
	r.familiesByID = make(map[string]LogicalModel, len(families))

	for _, family := range families {
		r.familiesByID[family.ID] = family
	}

	for _, alias := range aliases {
		if alias.WorkspaceID == nil {
			r.globalAliases[alias.Name] = alias
		} else {
			if r.workspaceAliases[*alias.WorkspaceID] == nil {
				r.workspaceAliases[*alias.WorkspaceID] = make(map[string]Alias)
			}
			r.workspaceAliases[*alias.WorkspaceID][alias.Name] = alias
		}
	}

	for _, offering := range offerings {
		r.offeringByID[offering.ID] = offering
		r.offeringsByLogical[offering.LogicalModelID] = append(
			r.offeringsByLogical[offering.LogicalModelID],
			offering,
		)
	}
}

// Resolve maps an alias to a ResolvedModel with full typed identity.
// Returns passthrough (IsPassthrough=true) if no alias matches.
// Returns ErrAliasAmbiguous if alias maps to a family with multiple offerings.
// Workspace-scoped aliases shadow global aliases (checked first when workspaceID is provided).
func (r *Resolver) Resolve(ctx context.Context, input string, workspaceID *uuid.UUID) (*core.ResolvedModel, error) {
	if input == "" {
		return &core.ResolvedModel{
			RawInput:        "",
			ProviderName:    "",
			UpstreamModelID: "",
			IsPassthrough:   true,
		}, nil
	}

	// Look up alias: workspace-scoped first, then global
	var alias Alias
	var found bool
	if workspaceID != nil {
		if wsAliases, ok := r.workspaceAliases[*workspaceID]; ok {
			alias, found = wsAliases[input]
		}
	}
	if !found {
		alias, found = r.globalAliases[input]
	}

	if !found {
		// No alias match → passthrough via SplitModelID
		provider, model := core.SplitModelID(input)
		return &core.ResolvedModel{
			RawInput:           input,
			OfferingID:         nil,
			FamilyID:           nil,
			ProviderName:       provider,
			UpstreamModelID:    model,
			CompatibilityAlias: input,
			IsPassthrough:      true,
		}, nil
	}

	// Direct offering alias
	if alias.OfferingID != "" {
		offering, ok := r.offeringByID[alias.OfferingID]
		if !ok {
			// Offering referenced by alias doesn't exist → passthrough
			provider, model := core.SplitModelID(input)
			return &core.ResolvedModel{
				RawInput:        input,
				ProviderName:    provider,
				UpstreamModelID: model,
				IsPassthrough:   true,
			}, nil
		}

		// Parse offering UUID
		offeringUUID, err := uuid.Parse(offering.ID)
		if err != nil {
			// Invalid UUID in catalog data → passthrough
			provider, model := core.SplitModelID(input)
			return &core.ResolvedModel{
				RawInput:        input,
				ProviderName:    provider,
				UpstreamModelID: model,
				IsPassthrough:   true,
			}, nil
		}

		// Parse family UUID if present
		var familyUUID *uuid.UUID
		if offering.LogicalModelID != "" {
			fam, err := uuid.Parse(offering.LogicalModelID)
			if err == nil {
				familyUUID = &fam
			}
		}

		return &core.ResolvedModel{
			RawInput:           input,
			OfferingID:         &offeringUUID,
			FamilyID:           familyUUID,
			ProviderName:       offering.ProviderName,
			UpstreamModelID:    offering.UpstreamModelID,
			CompatibilityAlias: input,
			IsPassthrough:      false,
		}, nil
	}

	// Logical model (family) alias
	if alias.LogicalModelID != "" {
		offerings := r.offeringsByLogical[alias.LogicalModelID]
		if len(offerings) == 0 {
			// No offerings for this logical model → passthrough
			provider, model := core.SplitModelID(input)
			return &core.ResolvedModel{
				RawInput:        input,
				ProviderName:    provider,
				UpstreamModelID: model,
				IsPassthrough:   true,
			}, nil
		}

		// Multiple offerings for family → ambiguous
		// Workspace defaults work via workspace-scoped aliases with the same name shadowing global aliases
		if len(offerings) > 1 {
			candidates := make([]string, len(offerings))
			for i, off := range offerings {
				candidates[i] = off.CompositeID()
			}
			return nil, &core.AmbiguousAliasError{
				Alias:      input,
				Candidates: candidates,
			}
		}

		// Single offering for family
		offering := offerings[0]
		offeringUUID, err := uuid.Parse(offering.ID)
		if err != nil {
			// Invalid UUID → passthrough
			provider, model := core.SplitModelID(input)
			return &core.ResolvedModel{
				RawInput:        input,
				ProviderName:    provider,
				UpstreamModelID: model,
				IsPassthrough:   true,
			}, nil
		}

		familyUUID, err := uuid.Parse(alias.LogicalModelID)
		if err != nil {
			// Invalid family UUID → passthrough
			provider, model := core.SplitModelID(input)
			return &core.ResolvedModel{
				RawInput:        input,
				ProviderName:    provider,
				UpstreamModelID: model,
				IsPassthrough:   true,
			}, nil
		}

		return &core.ResolvedModel{
			RawInput:           input,
			OfferingID:         &offeringUUID,
			FamilyID:           &familyUUID,
			ProviderName:       offering.ProviderName,
			UpstreamModelID:    offering.UpstreamModelID,
			CompatibilityAlias: input,
			IsPassthrough:      false,
		}, nil
	}

	// Alias has neither OfferingID nor LogicalModelID → passthrough
	provider, model := core.SplitModelID(input)
	return &core.ResolvedModel{
		RawInput:        input,
		ProviderName:    provider,
		UpstreamModelID: model,
		IsPassthrough:   true,
	}, nil
}
