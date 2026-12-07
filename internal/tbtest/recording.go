// Package tbtest provides fakes of testing.TB.
package tbtest

// A testing.TB that records a failure instead of ending the test.
//
// One reason to change: what a failure is recorded as.

import (
	"fmt"
	"testing"
)

// Recording is a testing.TB whose Fatalf appends the formatted message to
// Failures and returns instead of ending the test. Its other methods are
// those of the TB it wraps.
type Recording struct {
	testing.TB
	Failures []string
}

// Helper does nothing: the failure is recorded, not reported.
func (r *Recording) Helper() {}

// Fatalf records the failure and returns.
func (r *Recording) Fatalf(format string, args ...any) {
	r.Failures = append(r.Failures, fmt.Sprintf(format, args...))
}
