package collect

// Gathering one round under a caller's context: how long the round may run.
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
// ends answerMargin before ctx's deadline, or half way to it when the
// deadline is less than twice answerMargin away, and when ctx is cancelled.
// A deadline already passed stays as it is: context.WithDeadline never moves
// a parent's deadline later.
func (r *RoundRunner) Gather(ctx context.Context) ([]*dto.MetricFamily, error) {
	if deadline, ok := roundDeadline(ctx); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline)
		defer cancel()
	}
	return r.registry(ctx).Gather()
}

// roundDeadline is when a round gathered under ctx is to end: answerMargin
// before ctx's deadline, or half way to it from now when the deadline is less
// than twice answerMargin away, so a round runs for at least half the time
// left. It is false when ctx has no deadline.
func roundDeadline(ctx context.Context) (time.Time, bool) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return time.Time{}, false
	}
	return deadline.Add(-min(answerMargin, time.Until(deadline)/2)), true
}
