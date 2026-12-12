package collect

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for unhandled_noter.go: noting a key to its counter, and logging it
// the first time; and noting a nested key under its path.

func TestALoggingNoterLogsEachKeyOnceAtDebug(t *testing.T) {
	// A key costs one log record for the process lifetime, not one per
	// scrape, and at debug: a newer Kea can report many keys this exporter
	// does not read, and at info they would bury anything that matters on
	// every start. The counter counts each distinct key noted.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	keys := testUnhandledKeys()
	noter := loggingNoter{counter: keys, log: logger, message: "unhandled test key", attribute: "key"}
	counted := make(chan prometheus.Metric, 1)

	// Act
	for _, key := range []string{"a", "b", "a"} {
		noter.Note(key)
	}
	keys.Emit(counted)

	// Assert
	kept := records.All()
	logged := records.Values("unhandled test key", "key")
	allDebug := !slices.ContainsFunc(kept, func(record logtest.Record) bool { return record.Level != slog.LevelDebug })
	if len(kept) != 2 || !allDebug || !slices.Equal(logged, []string{"a", "b"}) {
		t.Errorf("logged %+v, want one debug record for a, then one for b", kept)
	}
	if got := promtest.Value(t, <-counted); got != 2 {
		t.Errorf("counter holds %v keys, want a and b", got)
	}
}

func TestALoggingNoterDoesNotLogAKeyTheCounterAlreadyHolds(t *testing.T) {
	// The counter outlives a scrape and the noter does not: a key seen on
	// an earlier scrape, through an earlier noter, is not logged again.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	keys := testUnhandledKeys()
	keys.Add("a")
	noter := loggingNoter{counter: keys, log: logger, message: "unhandled test key", attribute: "key"}

	// Act
	noter.Note("a")

	// Assert
	if kept := records.All(); len(kept) != 0 {
		t.Errorf("logged %+v for a key seen before, want nothing", kept)
	}
}

func TestAPathNoterNotesAKeyUnderItsPathWithinItsField(t *testing.T) {
	// A key of a nested object is noted under its dotted path, so the same
	// name in two objects stays two keys.

	// Arrange
	var notes collecttest.KeyRecorder
	noter := pathNoter{field: "high-availability.ha-servers.remote", unhandled: &notes}

	// Act
	noter.Note("clock-skew")

	// Assert
	if want := []string{"high-availability.ha-servers.remote.clock-skew"}; !slices.Equal(notes.Keys, want) {
		t.Errorf("noted %q, want %q", notes.Keys, want)
	}
}
