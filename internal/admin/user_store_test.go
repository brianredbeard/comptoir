package admin

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These exercise the input-guard branches that return before any DB access,
// so a nil pool is safe here.

func TestUserStore_SearchByEmail_ShortQuery(t *testing.T) {
	s := &UserStore{pool: nil}
	users, err := s.SearchByEmail(context.Background(), "ab", 10)
	require.NoError(t, err)
	assert.Empty(t, users)
	assert.NotNil(t, users) // returns empty non-nil slice
}

func TestUserStore_GetByIDs_Empty(t *testing.T) {
	s := &UserStore{pool: nil}
	result, err := s.GetByIDs(context.Background(), []uuid.UUID{})
	require.NoError(t, err)
	assert.NotNil(t, result)
	assert.Empty(t, result)
}
