package routeauthz

import (
	"context"
	"time"

	"github.com/redhat/chatplatform/internal/auth"
)

const authTimeSkew = 60 * time.Second

// RequireStepUp enforces that a StepUp-flagged route is invoked by a
// session-authenticated human whose last authentication is within maxAge.
// Non-session principals are refused outright (they cannot step up); a stale or
// absent freshness yields STEP_UP_REQUIRED with a step_up_url. Rejects AuthTime
// that is zero, stale (> maxAge), or future-dated beyond a small skew (60s).
// Fails closed.
func RequireStepUp(ctx context.Context, p *auth.PrincipalContext, maxAge time.Duration, stepUpURL string) *Denial {
	if p == nil || p.AuthMethod != auth.AuthMethodSession {
		return &Denial{Status: 403, Code: "STEP_UP_UNSUPPORTED", Msg: "this operation requires a session-authenticated human"}
	}
	su := auth.StepUpSessionFromContext(ctx)
	if su == nil {
		return &Denial{Status: 403, Code: "STEP_UP_UNSUPPORTED", Msg: "this operation requires a session-authenticated human"}
	}
	now := time.Now()
	if su.AuthTime.IsZero() || time.Since(su.AuthTime) > maxAge || su.AuthTime.After(now.Add(authTimeSkew)) {
		return &Denial{
			Status: 401, Code: "STEP_UP_REQUIRED", Msg: "recent re-authentication required",
			Detail: map[string]string{"step_up_url": stepUpURL},
		}
	}
	return nil
}
