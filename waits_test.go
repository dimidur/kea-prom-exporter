package main

import (
	"testing"
	"time"
)

// How long a test waits for what it expects before failing, rather than
// hanging until the package timeout.

// testWait is how long a test waits for something it expects.
const testWait = 5 * time.Second

// receive waits for a value on values, failing the test if none arrives
// within testWait.
func receive[T any](t *testing.T, values <-chan T, what string) T {
	t.Helper()
	select {
	case value := <-values:
		return value
	case <-time.After(testWait):
		t.Fatalf("timed out waiting for %s", what)
		var zero T
		return zero
	}
}
