package collect

// Whether a read's next call still fits before its round's deadline, and how
// long a call took.
//
// One reason to change: how a read judges whether its next call fits.

import (
	"context"
	"time"
)

// callTimesLeft is how many times the last call's time must be left before
// the deadline for the next call of the same kind to start: room for a call
// that takes longer than the last, without leaving much of the round unused.
const callTimesLeft = 2

// nextCallFits reports whether a call can start and end before ctx's
// deadline, judged by callTimesLeft times how long the last call of the same
// kind took, lastCallTook, zero before a first call, which then starts while
// the deadline has not passed. The time left is read on the deadline's own
// clock, the wall clock, as roundDeadline reads it; with no deadline every
// call fits.
func nextCallFits(ctx context.Context, lastCallTook time.Duration) bool {
	deadline, ok := ctx.Deadline()
	return !ok || time.Until(deadline) >= callTimesLeft*lastCallTook
}

// timedCall returns what call returns and how long it took, on the clock
// nextCallFits reads the time left on.
func timedCall[Result any](call func() (Result, error)) (Result, time.Duration, error) {
	started := time.Now()
	result, err := call()
	return result, time.Since(started), err
}
