package collect_test

import (
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// Tests for unhandled.go: noting, logging and counting what Kea reports that
// the exporter cannot read.

// unhandledKeysLoggingTo returns UnhandledKeys logging to logger.
func unhandledKeysLoggingTo(logger *slog.Logger) *collect.UnhandledKeys {
	return collect.NewUnhandledKeys(prometheus.NewDesc("test_unhandled", "Test unhandled keys.", nil, nil),
		logger, "unhandled test key", "key")
}

// metricValue is the value of metric as it would be exported.
func metricValue(t *testing.T, metric prometheus.Metric) float64 {
	t.Helper()
	var written dto.Metric
	if err := metric.Write(&written); err != nil {
		t.Fatalf("write %v: %v", metric.Desc(), err)
	}
	return promtest.SampleValue(&written)
}

func TestEachUnhandledKeyIsLoggedOnceAtDebug(t *testing.T) {
	// A key costs one log record for the process lifetime, not one per
	// scrape, and at debug: a newer Kea can report many keys this exporter
	// does not read, and at info they would bury anything that matters on
	// every start.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	keys := unhandledKeysLoggingTo(logger)

	// Act
	for _, key := range []string{"a", "b", "a"} {
		keys.Note(key)
	}

	// Assert
	kept := records.All()
	logged := records.Values("unhandled test key", "key")
	allDebug := !slices.ContainsFunc(kept, func(record logtest.Record) bool { return record.Level != slog.LevelDebug })
	if len(kept) != 2 || !allDebug || !slices.Equal(logged, []string{"a", "b"}) {
		t.Errorf("logged %+v, want one debug record for a, then one for b", kept)
	}
}

func TestTheUnhandledGaugeCountsDistinctKeys(t *testing.T) {
	// The names only reach the debug log, so the count has to be a metric:
	// otherwise drift after a Kea upgrade needs a restart at a higher log
	// level to discover.

	// Arrange
	keys := unhandledKeysLoggingTo(logtest.QuietLogger)
	for _, key := range []string{"a", "b", "a"} {
		keys.Note(key)
	}
	counted := make(chan prometheus.Metric, 1)

	// Act
	keys.Emit(counted)

	// Assert
	if got := metricValue(t, <-counted); got != 2 {
		t.Errorf("gauge = %v, want 2 distinct keys", got)
	}
}

func TestConcurrentNotesCountEveryKeyOnce(t *testing.T) {
	// Overlapping scrapes note keys at the same time: an unsynchronised
	// write is what `go test -race` flags here, and a key counted twice or
	// lost shows in the gauge.

	// Arrange
	keys := unhandledKeysLoggingTo(logtest.QuietLogger)
	const distinctKeys = 16

	// Act
	var noting sync.WaitGroup
	for scraper := range 4 {
		noting.Go(func() {
			for key := range distinctKeys {
				keys.Note(fmt.Sprintf("key-%d", (key+scraper)%distinctKeys))
			}
		})
	}
	noting.Wait()
	counted := make(chan prometheus.Metric, 1)
	keys.Emit(counted)

	// Assert
	if got := metricValue(t, <-counted); got != distinctKeys {
		t.Errorf("gauge = %v after concurrent notes, want %d distinct keys", got, distinctKeys)
	}
}
