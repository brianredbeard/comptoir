package auth

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStepUpSessionContext(t *testing.T) {
	assert.Nil(t, StepUpSessionFromContext(context.Background()))
	su := &StepUpSession{ID: "sid", UserSub: "sub", AuthTime: time.Unix(1000, 0), Acr: "1"}
	ctx := WithStepUpSession(context.Background(), su)
	got := StepUpSessionFromContext(ctx)
	require.NotNil(t, got)
	assert.Equal(t, "sid", got.ID)
	assert.Equal(t, "sub", got.UserSub)
	assert.Equal(t, int64(1000), got.AuthTime.Unix())
}
