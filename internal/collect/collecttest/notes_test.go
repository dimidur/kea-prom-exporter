package collecttest

import (
	"slices"
	"testing"
)

// Tests for notes.go: a noter that records the keys noted.

func TestNotesRecordsEachKeyInOrder(t *testing.T) {
	// Notes keeps every key, as often and in the order it was noted:
	// counting a key once is the job of the code under test, not the fake's.

	// Arrange
	var notes Notes

	// Act
	notes.Note("a")
	notes.Note("b")
	notes.Note("a")

	// Assert
	if want := (Notes{"a", "b", "a"}); !slices.Equal(notes, want) {
		t.Errorf("notes = %q, want %q", notes, want)
	}
}
