package collect

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// Tests for call_fit.go: whether a read's next call fits before its round's
// deadline, and how long a call took. They run in a synctest bubble, whose
// clock moves only when every goroutine in it is blocked.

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

func TestATimedCallReturnsWhatTheCallReturnsAndHowLongItTook(t *testing.T) {
	// nextCallFits judges the next call by how long the last took, so a
	// time measured short lets a call start that cannot end before the
	// deadline, and one measured long stops a read that had time to go on;
	// a failed call takes time too, and its result and error must reach the
	// caller as the call gave them.
	failure := errors.New("refused")
	tests := []struct {
		name       string
		takes      time.Duration
		result     string
		err        error
		wantResult string
	}{
		{"a call that answers", 250 * time.Millisecond, "answer", nil, "answer"},
		{"a call that fails", 2 * time.Second, "", failure, ""},
		{"a call that takes no time", 0, "answer", nil, "answer"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Arrange
				call := func() (string, error) {
					time.Sleep(testCase.takes)
					return testCase.result, testCase.err
				}

				// Act
				result, took, err := timedCall(call)

				// Assert
				if result != testCase.wantResult || took != testCase.takes || !errors.Is(err, testCase.err) {
					t.Errorf("timedCall = %q, %v, %v; want %q, %v, %v", result, took, err, testCase.wantResult, testCase.takes, testCase.err)
				}
			})
		})
	}
}
