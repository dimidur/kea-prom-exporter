// Package tbtest is a testing.TB for running a test helper's own failure
// path. Only tests import it.
package tbtest

// A testing.TB that records a failure instead of ending the test.
//
// One reason to change: what a test needs to see of a helper's failure.

import (
	"fmt"
	"testing"
)

// Recording is a testing.TB whose Fatalf records the failure and returns
// instead of ending the test, so a helper's failure path can be run and seen.
// Everything else is the TB it wraps.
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
