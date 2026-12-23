package collect

// Gathering one round under a caller's context: how long the round may run,
// and whether one more call still fits in it.
//
// One reason to change: how a round fits within its caller's deadline.

import (
	"context"
	"time"

	dto "github.com/prometheus/client_model/go"
)

// answerMargin is how long before its caller's deadline a round ends, at
// most: a round whose commands run out of time still has to report them as
// failed, and that report has to reach the caller in time.
const answerMargin = 100 * time.Millisecond

// Gather runs one round under ctx and returns what it gathered. The round
// ends answerMargin before ctx's deadline, or half way to it when that is
// sooner, and when ctx is cancelled. A deadline already passed stays as it
// is: context.WithDeadline never moves a parent's deadline later.
func (r *RoundRunner) Gather(ctx context.Context) ([]*dto.MetricFamily, error) {
	if deadline, ok := roundDeadline(ctx); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline)
		defer cancel()
	}
	return r.registry(ctx).Gather()
}

// roundDeadline is when a round gathered under ctx is to end: answerMargin
// before ctx's deadline, or half way to it from now when that is sooner. It
// is false when ctx has no deadline.
func roundDeadline(ctx context.Context) (time.Time, bool) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return time.Time{}, false
	}
	return deadline.Add(-min(answerMargin, time.Until(deadline)/2)), true
}

// nextCallFits reports whether a call can start and end before ctx's
// deadline, judged by twice how long the last call of the same kind took,
// lastCallTook, zero before a first call, which then starts while the
// deadline has not passed. The time left is read on the deadline's own
// clock, the wall clock, as roundDeadline reads it; with no deadline every
// call fits.
func nextCallFits(ctx context.Context, lastCallTook time.Duration) bool {
	deadline, ok := ctx.Deadline()
	return !ok || time.Until(deadline) >= 2*lastCallTook
}
