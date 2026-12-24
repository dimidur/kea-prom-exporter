package collect

import (
	"testing"
	"time"
)

// Tests for unix_time.go: a moment as a gauge value.

func TestAMomentIsExportedAsUnixSecondsWithItsFraction(t *testing.T) {
	// A read-time gauge compared against time() in an alert is in seconds
	// since the epoch, and keeps the fraction of a second, so two reads in
	// the same second still tell apart.

	// Arrange
	when := time.Unix(1, 500_000_000)

	// Act
	seconds := unixSeconds(when)

	// Assert
	if seconds != 1.5 {
		t.Errorf("unixSeconds(%v) = %v, want 1.5", when, seconds)
	}
}
