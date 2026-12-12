package tbtest

import "testing"

// Tests for recording.go: the TB that records a failure.

func TestRecordingKeepsEachFailureAndCarriesOn(t *testing.T) {
	// Fatalf returns, so every failure is kept, in order and formatted.

	// Arrange
	recording := &Recording{TB: t}

	// Act
	recording.Helper()
	recording.Fatalf("read %s: %d", "capture", 1)
	recording.Fatalf("second")

	// Assert
	if len(recording.Failures) != 2 || recording.Failures[0] != "read capture: 1" || recording.Failures[1] != "second" {
		t.Errorf("Failures = %q, want both, formatted", recording.Failures)
	}
}
