package routeauthz

import (
	"context"
	"testing"
	"time"

	"github.com/redhat/chatplatform/internal/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sessionPrincipal() *auth.PrincipalContext {
	return &auth.PrincipalContext{PrincipalType: auth.PrincipalUser, AuthMethod: auth.AuthMethodSession}
}

func TestRequireStepUp(t *testing.T) {
	maxAge := 5 * time.Minute
	url := "/api/v1/auth/step-up?return_to=%2Fx"

	t.Run("fresh step-up allowed", func(t *testing.T) {
		ctx := auth.WithStepUpSession(context.Background(), &auth.StepUpSession{StepUpAt: time.Now()})
		assert.Nil(t, RequireStepUp(ctx, sessionPrincipal(), maxAge, "", url))
	})
	t.Run("stale step-up -> 401 STEP_UP_REQUIRED with url", func(t *testing.T) {
		ctx := auth.WithStepUpSession(context.Background(), &auth.StepUpSession{StepUpAt: time.Now().Add(-10 * time.Minute)})
		d := RequireStepUp(ctx, sessionPrincipal(), maxAge, "", url)
		require.NotNil(t, d)
		assert.Equal(t, 401, d.Status)
		assert.Equal(t, "STEP_UP_REQUIRED", d.Code)
		assert.Equal(t, url, d.Detail["step_up_url"])
	})
	t.Run("zero StepUpAt fails closed", func(t *testing.T) {
		ctx := auth.WithStepUpSession(context.Background(), &auth.StepUpSession{})
		d := RequireStepUp(ctx, sessionPrincipal(), maxAge, "", url)
		require.NotNil(t, d)
		assert.Equal(t, 401, d.Status)
	})
	// Core TM-033 fix: a fresh ORDINARY LOGIN (fresh AuthTime) but NO completed
	// step-up (zero StepUpAt) must be DENIED. This is what previously passed the
	// gate and defeated the control.
	t.Run("fresh AuthTime but zero StepUpAt -> DENIED (TM-033)", func(t *testing.T) {
		ctx := auth.WithStepUpSession(context.Background(), &auth.StepUpSession{AuthTime: time.Now()})
		d := RequireStepUp(ctx, sessionPrincipal(), maxAge, "", url)
		require.NotNil(t, d, "an ordinary fresh login must NOT satisfy step-up")
		assert.Equal(t, 401, d.Status)
		assert.Equal(t, "STEP_UP_REQUIRED", d.Code)
	})
	t.Run("PAT principal -> 403 STEP_UP_UNSUPPORTED", func(t *testing.T) {
		p := &auth.PrincipalContext{PrincipalType: auth.PrincipalUser, AuthMethod: auth.AuthMethodPAT}
		d := RequireStepUp(context.Background(), p, maxAge, "", url)
		require.NotNil(t, d)
		assert.Equal(t, 403, d.Status)
		assert.Equal(t, "STEP_UP_UNSUPPORTED", d.Code)
	})
	t.Run("session method but no StepUpSession -> 403 (fail closed)", func(t *testing.T) {
		d := RequireStepUp(context.Background(), sessionPrincipal(), maxAge, "", url)
		require.NotNil(t, d)
		assert.Equal(t, 403, d.Status)
	})
	t.Run("future StepUpAt beyond skew (10m) -> 401 STEP_UP_REQUIRED", func(t *testing.T) {
		ctx := auth.WithStepUpSession(context.Background(), &auth.StepUpSession{StepUpAt: time.Now().Add(10 * time.Minute)})
		d := RequireStepUp(ctx, sessionPrincipal(), maxAge, "", url)
		require.NotNil(t, d)
		assert.Equal(t, 401, d.Status)
		assert.Equal(t, "STEP_UP_REQUIRED", d.Code)
	})
	t.Run("future StepUpAt within skew (30s) -> allowed", func(t *testing.T) {
		ctx := auth.WithStepUpSession(context.Background(), &auth.StepUpSession{StepUpAt: time.Now().Add(30 * time.Second)})
		d := RequireStepUp(ctx, sessionPrincipal(), maxAge, "", url)
		assert.Nil(t, d)
	})
	t.Run("minACR mismatch -> 401 STEP_UP_REQUIRED", func(t *testing.T) {
		ctx := auth.WithStepUpSession(context.Background(), &auth.StepUpSession{StepUpAt: time.Now(), Acr: "1"})
		d := RequireStepUp(ctx, sessionPrincipal(), maxAge, "aal2", url)
		require.NotNil(t, d)
		assert.Equal(t, 401, d.Status)
		assert.Equal(t, "STEP_UP_REQUIRED", d.Code)
	})
	t.Run("minACR match -> allowed", func(t *testing.T) {
		ctx := auth.WithStepUpSession(context.Background(), &auth.StepUpSession{StepUpAt: time.Now(), Acr: "aal2"})
		assert.Nil(t, RequireStepUp(ctx, sessionPrincipal(), maxAge, "aal2", url))
	})
}
