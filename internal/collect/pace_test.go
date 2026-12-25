package collect

import (
	"testing"
	"time"

	"golang.org/x/time/rate"
)

// Tests for pace.go: a limiter emptied at an instant, so a paced read's
// next turn comes only as its limit refills it.

func TestALimiterEmptiedAtAnInstantAllowsOnlyWhatItRefillsAfter(t *testing.T) {
	// A paced read's next turn comes as the limit refills after the read
	// ends: a limiter left full would allow a whole read's worth at once,
	// so the lease pages or the subnet refresh paced by it would come back
	// to back rather than spread over the interval. One event a second
	// with room for three: none at the instant emptied, one a second
	// later and not a millisecond before, all three three seconds later.
	// The limiter rounds a wait of under a nanosecond to none, so a
	// millisecond is the boundary row's step.
	emptiedAt := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		after  time.Duration
		events int
		want   bool
	}{
		{"one at the instant emptied", 0, 1, false},
		{"one a millisecond short of a second later", time.Second - time.Millisecond, 1, false},
		{"one a second later", time.Second, 1, true},
		{"three a millisecond short of three seconds later", 3*time.Second - time.Millisecond, 3, false},
		{"three three seconds later", 3 * time.Second, 3, true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			limiter := limiterEmptiedAt(rate.Every(time.Second), 3, emptiedAt)

			// Act
			allowed := limiter.AllowN(emptiedAt.Add(testCase.after), testCase.events)

			// Assert
			if allowed != testCase.want {
				t.Errorf("%d allowed %v after emptying = %v, want %v", testCase.events, testCase.after, allowed, testCase.want)
			}
		})
	}
}
