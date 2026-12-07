package collecttest

import (
	"testing"
	"time"
)

// Tests for clock.go: a clock that moves only when told to.

func TestTheClockMovesOnlyWhenTold(t *testing.T) {
	// A zero clock reads the zero time until it is moved, and then reads
	// exactly as far on as it was moved.

	// Arrange
	clock := &Clock{}
	before := clock.Now()

	// Act
	clock.Advance(time.Second)

	// Assert
	if !before.IsZero() {
		t.Errorf("a zero clock reads %v, want the zero time", before)
	}
	if clock.Now().Sub(time.Time{}) != time.Second {
		t.Errorf("clock reads %v, want one second on", clock.Now())
	}
}

func TestAStoppedClockReadsTheZeroTime(t *testing.T) {
	// A stopped clock never moves, so a duration measured by it is 0.

	// Arrange: a stopped clock has nothing to set

	// Act
	first, second := Stopped(), Stopped()

	// Assert
	if !first.IsZero() || !second.Equal(first) {
		t.Errorf("Stopped read %v then %v, want the zero time both times", first, second)
	}
}

func TestAClockCanStartAtAnyTime(t *testing.T) {
	// A clock at a real date cannot be reached from the zero time with
	// Advance: a Duration spans about 292 years.

	// Arrange
	at := time.Unix(1_800_000_000, 0)

	// Act
	clock := ClockAt(at)

	// Assert
	if !clock.Now().Equal(at) {
		t.Errorf("clock reads %v, want %v", clock.Now(), at)
	}
}
