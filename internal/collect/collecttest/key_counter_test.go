package collecttest

import (
	"slices"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// Tests for key_counter.go: the counter that records what it is given.

func TestAKeyCounterRecordsEveryKeyAndSendsNothing(t *testing.T) {
	// A scraper test reads back every key the scraper noted, repeats
	// included, and how often the count was sent. Add reports a first
	// sighting as a real counter does, so a scraper logs as it would in
	// production; Describe and Emit send nothing, since the real count is
	// not what a scraper test checks.

	// Arrange
	var counter KeyCounter
	described := make(chan *prometheus.Desc, 1)
	emitted := make(chan prometheus.Metric, 1)

	// Act
	var firsts []bool
	for _, key := range []string{"a", "b", "a"} {
		firsts = append(firsts, counter.Add(key))
	}
	counter.Describe(described)
	counter.Emit(emitted)

	// Assert
	if want := []string{"a", "b", "a"}; !slices.Equal(counter.Keys, want) {
		t.Errorf("Keys = %q, want %q", counter.Keys, want)
	}
	if want := []bool{true, true, false}; !slices.Equal(firsts, want) {
		t.Errorf("Add(a, b, a) reported %v, want %v", firsts, want)
	}
	if counter.Emits != 1 || len(emitted) != 0 || len(described) != 0 {
		t.Errorf("Emit recorded %d calls and sent %d metrics, Describe sent %d descriptors; want 1, none and none",
			counter.Emits, len(emitted), len(described))
	}
}
