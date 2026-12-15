package main

import (
	"errors"
	"testing"
	"time"
)

// Tests for duration.go: what a duration flag holds, and how it refuses a
// value that does not parse.

func TestDurationHoldsWhatParses(t *testing.T) {
	// The duration parsed is the one held, and the one String prints for
	// --help and for a problem that names the value kept.
	tests := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{name: "seconds", value: "12s", want: 12 * time.Second},
		{name: "minutes and seconds", value: "1m30s", want: 90 * time.Second},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			held := duration(5 * time.Second)

			// Act
			err := held.Set(testCase.value)

			// Assert
			if err != nil {
				t.Fatalf("Set(%q) = %v, want nil", testCase.value, err)
			}
			if time.Duration(held) != testCase.want {
				t.Errorf("held %v, want %v", time.Duration(held), testCase.want)
			}
			if held.String() != testCase.want.String() {
				t.Errorf("String() = %q, want %q", held.String(), testCase.want.String())
			}
		})
	}
}

func TestDurationRefusesWhatDoesNotParseWithoutQuotingIt(t *testing.T) {
	// A value that does not parse is refused, the duration held is kept, and
	// the refusal does not quote the value, which may be a password set in
	// the wrong variable.

	// Arrange
	held := duration(5 * time.Second)

	// Act
	err := held.Set(sentinelPassword)

	// Assert
	if !errors.Is(err, errNotADuration) {
		t.Errorf("Set = %v, want errNotADuration", err)
	}
	if err != nil && holdsSecret(err.Error()) {
		t.Errorf("Set = %v, which quotes the value refused", err)
	}
	if time.Duration(held) != 5*time.Second {
		t.Errorf("held %v, want 5s kept", time.Duration(held))
	}
}
