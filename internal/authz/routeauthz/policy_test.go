package routeauthz

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRegistrySetLookup(t *testing.T) {
	r := NewRegistry()
	r.Set("GET", "/api/v1/admin/users", Policy{Authz: PlatformAdmin})
	r.Set("POST", "/api/v1/admin/users", Policy{Authz: PlatformAdmin, StepUp: true})

	got, ok := r.Lookup("GET", "/api/v1/admin/users")
	assert.True(t, ok)
	assert.Equal(t, PlatformAdmin, got.Authz)
	assert.False(t, got.StepUp)

	got, ok = r.Lookup("POST", "/api/v1/admin/users")
	assert.True(t, ok)
	assert.True(t, got.StepUp)

	_, ok = r.Lookup("DELETE", "/api/v1/admin/users")
	assert.False(t, ok, "unregistered method must miss")

	_, ok = r.Lookup("GET", "/api/v1/nope")
	assert.False(t, ok)
}

func TestRegistryRoutesSorted(t *testing.T) {
	r := NewRegistry()
	r.Set("POST", "/b", Policy{Authz: Public})
	r.Set("GET", "/a", Policy{Authz: Public})
	routes := r.Routes()
	assert.Equal(t, []RouteKey{{"GET", "/a"}, {"POST", "/b"}}, routes)
}
