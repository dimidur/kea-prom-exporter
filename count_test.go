package main

import (
	"errors"
	"testing"
)

// Tests for count.go: what a count flag holds, and how it refuses a value
// that does not parse.

func TestCountHoldsWhatParses(t *testing.T) {
	// The count parsed is the one held, and the one String prints for --help
	// and for a problem that names the value kept, up to the largest a
	// uint32 holds.
	tests := []struct {
		name  string
		value string
		want  uint32
	}{
		{name: "a page size", value: "2500", want: 2500},
		{name: "the largest", value: "4294967295", want: 4294967295},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			held := count(1000)

			// Act
			err := held.Set(testCase.value)

			// Assert
			if err != nil {
				t.Fatalf("Set(%q) = %v, want nil", testCase.value, err)
			}
			if uint32(held) != testCase.want || held.String() != testCase.value {
				t.Errorf("held %d, printed %q; want %d, %q", uint32(held), held.String(), testCase.want, testCase.value)
			}
		})
	}
}

func TestCountRefusesWhatDoesNotParseWithoutQuotingIt(t *testing.T) {
	// A value that is not a whole number from 0 to 4294967295 is refused,
	// the count held is kept, and the refusal does not quote the value,
	// which may be a password set in the wrong variable.
	tests := []struct {
		name  string
		value string
	}{
		{"a password", sentinelPassword},
		{"a negative number", "-1"},
		{"one past the largest", "4294967296"},
		{"an exponent", "1e3"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			held := count(1000)

			// Act
			err := held.Set(testCase.value)

			// Assert
			if !errors.Is(err, errNotACount) {
				t.Errorf("Set = %v, want errNotACount", err)
			}
			if err != nil && holdsSecret(err.Error()) {
				t.Errorf("Set = %v, which quotes the value refused", err)
			}
			if uint32(held) != 1000 {
				t.Errorf("held %d, want 1000 kept", uint32(held))
			}
		})
	}
}
