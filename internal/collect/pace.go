package collect

// Pacing a read of Kea: when its next turn comes.
//
// One reason to change: how a paced read's next turn is set.

import (
	"time"

	"golang.org/x/time/rate"
)

// limiterEmptiedAt returns a limiter of limit with room for burst events,
// every one taken at now, so the next is allowed only as limit refills it
// after now. A new limiter starts full, which would allow them at once.
func limiterEmptiedAt(limit rate.Limit, burst int, now time.Time) *rate.Limiter {
	limiter := rate.NewLimiter(limit, burst)
	limiter.AllowN(now, burst)
	return limiter
}
