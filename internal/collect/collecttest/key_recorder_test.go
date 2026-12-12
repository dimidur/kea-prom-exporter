package collecttest

import (
	"slices"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// Tests for key_recorder.go: recording the keys a scraper notes.

func TestAKeyRecorderRecordsEveryKeyAndSendsNothing(t *testing.T) {
	// A scraper test reads back every key the scraper noted, repeats
	// included, and how often the count was sent. Add reports a first
	// sighting as a real counter does, so a scraper logs as it would in
	// production; Note records as Add does; Describe and Emit send nothing,
	// since the real count is not what a scraper test checks.

	// Arrange
	var recorder KeyRecorder
	described := make(chan *prometheus.Desc, 1)
	emitted := make(chan prometheus.Metric, 1)

	// Act
	var firsts []bool
	for _, key := range []string{"a", "b", "a"} {
		firsts = append(firsts, recorder.Add(key))
	}
	recorder.Note("c")
	recorder.Describe(described)
	recorder.Emit(emitted)

	// Assert
	if want := []string{"a", "b", "a", "c"}; !slices.Equal(recorder.Keys, want) {
		t.Errorf("Keys = %q, want %q", recorder.Keys, want)
	}
	if want := []bool{true, true, false}; !slices.Equal(firsts, want) {
		t.Errorf("Add(a, b, a) reported %v, want %v", firsts, want)
	}
	if recorder.Emits != 1 || len(emitted) != 0 || len(described) != 0 {
		t.Errorf("Emit recorded %d calls and sent %d metrics, Describe sent %d descriptors; want 1, none and none",
			recorder.Emits, len(emitted), len(described))
	}
}
