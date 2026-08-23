package auth

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

func TestActorInfo(t *testing.T) {
	t.Run("returns unknown when no principal in context", func(t *testing.T) {
		actorType, actorID := ActorInfo(context.Background())
		assert.Equal(t, "unknown", actorType)
		assert.Equal(t, "", actorID)
	})

	t.Run("returns user principal type and id", func(t *testing.T) {
		uid := uuid.New()
		ctx := WithPrincipal(context.Background(), &PrincipalContext{
			PrincipalType: PrincipalUser,
			PrincipalID:   uid.String(),
		})
		actorType, actorID := ActorInfo(ctx)
		assert.Equal(t, "user", actorType)
		assert.Equal(t, uid.String(), actorID)
	})

	t.Run("returns service account principal type and id", func(t *testing.T) {
		ctx := WithPrincipal(context.Background(), &PrincipalContext{
			PrincipalType: PrincipalServiceAccount,
			PrincipalID:   "automation-bot",
		})
		actorType, actorID := ActorInfo(ctx)
		assert.Equal(t, "service_account", actorType)
		assert.Equal(t, "automation-bot", actorID)
	})
}
