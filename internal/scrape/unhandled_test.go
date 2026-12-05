package scrape_test

import (
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/scrape"
	"github.com/dimidur/kea-prom-exporter/internal/scrape/scrapetest"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// Tests for unhandled.go: noting, logging and counting what Kea reports that
// the exporter cannot read.

// testUnhandledKeys is a kind of unhandled key logging to logger.
func testUnhandledKeys(logger *slog.Logger) *scrape.UnhandledKeys {
	return &scrape.UnhandledKeys{
		Gauge:     prometheus.NewDesc("test_unhandled", "Test unhandled keys.", nil, nil),
		Log:       logger,
		Message:   "unhandled test key",
		Attribute: "key",
	}
}

// metricValue is the value of metric as it would be exported.
func metricValue(t *testing.T, metric prometheus.Metric) float64 {
	t.Helper()
	var written dto.Metric
	if err := metric.Write(&written); err != nil {
		t.Fatalf("write %v: %v", metric.Desc(), err)
	}
	return scrapetest.SampleValue(&written)
}

func TestEachUnhandledKeyIsLoggedOnceAtDebug(t *testing.T) {
	// A key costs one log line for the process lifetime, not one per scrape,
	// and at debug: a newer Kea can report many keys this exporter does not
	// read, and at info they would bury anything that matters on every start.

	// Arrange
	logger, logs := scrapetest.CapturingLogger(slog.LevelDebug)
	unhandled := testUnhandledKeys(logger)

	// Act
	for _, key := range []string{"a", "b", "a"} {
		unhandled.Note(key)
	}

	// Assert
	for _, key := range []string{"a", "b"} {
		line := "level=DEBUG msg=\"unhandled test key\" key=" + key + "\n"
		if lines := strings.Count(logs.String(), line); lines != 1 {
			t.Errorf("%d debug lines naming %s, want 1:\n%s", lines, key, logs.String())
		}
	}
	if lines := strings.Count(logs.String(), "\n"); lines != 2 {
		t.Errorf("%d log lines for two keys, want 2:\n%s", lines, logs.String())
	}
}

func TestTheUnhandledGaugeCountsDistinctKeys(t *testing.T) {
	// The names only reach the debug log, so the count has to be a metric:
	// otherwise drift after a Kea upgrade needs a restart at a higher log
	// level to discover.

	// Arrange
	unhandled := testUnhandledKeys(scrapetest.QuietLogger)
	for _, key := range []string{"a", "b", "a"} {
		unhandled.Note(key)
	}
	counted := make(chan prometheus.Metric, 1)

	// Act
	unhandled.Emit(counted)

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
	unhandled := testUnhandledKeys(scrapetest.QuietLogger)
	const keys = 16

	// Act
	var noting sync.WaitGroup
	for scraper := range 4 {
		noting.Go(func() {
			for key := range keys {
				unhandled.Note(fmt.Sprintf("key-%d", (key+scraper)%keys))
			}
		})
	}
	noting.Wait()
	counted := make(chan prometheus.Metric, 1)
	unhandled.Emit(counted)

	// Assert
	if got := metricValue(t, <-counted); got != keys {
		t.Errorf("gauge = %v after concurrent notes, want %d distinct keys", got, keys)
	}
}
