package routeauthz

import (
	"context"
	"time"

	"github.com/redhat/chatplatform/internal/auth"
)

const authTimeSkew = 60 * time.Second

// RequireStepUp enforces that a StepUp-flagged route is invoked by a
// session-authenticated human who has completed a DISTINCT step-up
// re-authentication within maxAge. TM-033: the gate is su.StepUpAt — set ONLY by
// the step-up callback — NOT su.AuthTime, so an ordinary login within maxAge does
// not satisfy step-up. Non-session principals are refused outright (they cannot
// step up, e.g. PAT/service-account → STEP_UP_UNSUPPORTED); a zero, stale
// (> maxAge), or future-dated (beyond a 60s skew) StepUpAt yields
// STEP_UP_REQUIRED with a step_up_url. When minACR is non-empty, the completed
// step-up must also carry that exact ACR (a fresh step-up at the required ACR is
// needed otherwise). NOTE: minACR is an exact-match check; ordered LoA
// comparison is future work. Fails closed.
func RequireStepUp(ctx context.Context, p *auth.PrincipalContext, maxAge time.Duration, minACR, stepUpURL string) *Denial {
	if p == nil || p.AuthMethod != auth.AuthMethodSession {
		return &Denial{Status: 403, Code: "STEP_UP_UNSUPPORTED", Msg: "this operation requires a session-authenticated human"}
	}
	su := auth.StepUpSessionFromContext(ctx)
	if su == nil {
		return &Denial{Status: 403, Code: "STEP_UP_UNSUPPORTED", Msg: "this operation requires a session-authenticated human"}
	}
	now := time.Now()
	if su.StepUpAt.IsZero() || time.Since(su.StepUpAt) > maxAge || su.StepUpAt.After(now.Add(authTimeSkew)) {
		return stepUpRequired(stepUpURL)
	}
	if minACR != "" && su.Acr != minACR {
		return stepUpRequired(stepUpURL)
	}
	return nil
}

func stepUpRequired(stepUpURL string) *Denial {
	return &Denial{
		Status: 401, Code: "STEP_UP_REQUIRED", Msg: "recent re-authentication required",
		Detail: map[string]string{"step_up_url": stepUpURL},
	}
}
