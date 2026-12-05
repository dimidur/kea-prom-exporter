package scrapetest

import (
	"testing"
	"time"
)

// Tests for report.go: what a collector under test reports to.

func TestReportTimesNothingAndTheClockMovesOnlyWhenTold(t *testing.T) {
	// A test either does not look at the duration, and gets a clock that
	// never moves, or moves the clock itself.

	// Arrange
	report := Report(QuietLogger)
	clock := &Clock{}

	// Act
	clock.Advance(time.Second)

	// Assert
	if !report.Now().IsZero() || report.Log != QuietLogger {
		t.Errorf("Report = %+v, want a stopped clock and the given logger", report)
	}
	if clock.Now().Sub(time.Time{}) != time.Second {
		t.Errorf("clock reads %v, want one second on", clock.Now())
	}
}

func TestAClockCanStartAtAnyTime(t *testing.T) {
	// A test of a timestamp needs a clock at a real date, which Advance
	// cannot reach from the zero time: a Duration spans about 292 years.

	// Arrange
	at := time.Unix(1_800_000_000, 0)

	// Act
	clock := ClockAt(at)

	// Assert
	if !clock.Now().Equal(at) {
		t.Errorf("clock reads %v, want %v", clock.Now(), at)
	}
}
