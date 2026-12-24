package collect

// A moment as a gauge value: seconds since the Unix epoch.
//
// One reason to change: the value a moment is exported as.

import "time"

// unixSeconds is when as seconds since the Unix epoch, to the nanosecond.
func unixSeconds(when time.Time) float64 {
	return float64(when.UnixNano()) / float64(time.Second)
}
