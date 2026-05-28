package router

import (
	"context"

	"github.com/google/uuid"
)

// RoutePreferenceResolver determines routing preference per request context.
type RoutePreferenceResolver interface {
	ResolvePreference(ctx context.Context, workspaceID *uuid.UUID, endpointID *uuid.UUID) RoutePreference
}

// StaticPreferenceResolver always returns a single configured preference.
type StaticPreferenceResolver struct {
	preference RoutePreference
}

// NewStaticPreferenceResolver creates a resolver that always returns the given preference.
func NewStaticPreferenceResolver(pref RoutePreference) *StaticPreferenceResolver {
	return &StaticPreferenceResolver{preference: pref}
}

// ResolvePreference returns the statically configured preference.
func (s *StaticPreferenceResolver) ResolvePreference(_ context.Context, _ *uuid.UUID, _ *uuid.UUID) RoutePreference {
	return s.preference
}
