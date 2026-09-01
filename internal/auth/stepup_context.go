package auth

import (
	"context"
	"time"
)

// StepUpSession is the immutable, token-free view of a session's authentication
// freshness placed in request context for session principals. It deliberately
// excludes the OAuth token and any mutable session object.
type StepUpSession struct {
	ID       string
	UserSub  string
	Acr      string
	AuthTime time.Time
	StepUpAt time.Time // last completed step-up re-authentication (TM-033 gate)
}

type stepUpCtxKey struct{}

func WithStepUpSession(ctx context.Context, s *StepUpSession) context.Context {
	return context.WithValue(ctx, stepUpCtxKey{}, s)
}

func StepUpSessionFromContext(ctx context.Context) *StepUpSession {
	s, _ := ctx.Value(stepUpCtxKey{}).(*StepUpSession)
	return s
}
