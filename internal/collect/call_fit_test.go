package collect

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// Tests for call_fit.go: whether a read's next call fits before its round's
// deadline. They run in a synctest bubble, whose clock moves only when every
// goroutine in it is blocked.

func TestACallFitsWithTwiceTheLastCallsTimeLeft(t *testing.T) {
	// A call starts only with twice the last call's time left before the
	// deadline, a first call whenever the deadline has not passed, and any
	// call without a deadline: a call that cannot end in time would leave
	// the round no time to report it.
	tests := []struct {
		name         string
		left         time.Duration
		hasDeadline  bool
		lastCallTook time.Duration
		want         bool
	}{
		{"no deadline", 0, false, time.Hour, true},
		{"a first call before the deadline", time.Second, true, 0, true},
		{"a first call exactly at the deadline", 0, true, 0, true},
		{"a first call past the deadline", -time.Second, true, 0, false},
		{"more than twice left", 3 * time.Second, true, time.Second, true},
		{"exactly twice left", 2 * time.Second, true, time.Second, true},
		{"just under twice left", 2*time.Second - time.Millisecond, true, time.Second, false},
		{"less than twice left", time.Second, true, time.Second, false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Arrange
				ctx := t.Context()
				if testCase.hasDeadline {
					var cancel context.CancelFunc
					ctx, cancel = context.WithDeadline(ctx, time.Now().Add(testCase.left))
					defer cancel()
				}

				// Act
				fits := nextCallFits(ctx, testCase.lastCallTook)

				// Assert
				if fits != testCase.want {
					t.Errorf("nextCallFits = %v, want %v", fits, testCase.want)
				}
			})
		})
	}
}
