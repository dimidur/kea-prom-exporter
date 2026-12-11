package collect

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// Tests for unhandled.go: counting what Kea reports that the exporter cannot
// read.

// testUnhandledKeys returns unhandledKeys counting in a gauge of its own.
func testUnhandledKeys() *unhandledKeys {
	return newUnhandledKeys(prometheus.NewDesc("test_unhandled", "Test unhandled keys.", nil, nil))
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

func TestAddReportsOnlyTheFirstSightingOfAKey(t *testing.T) {
	// A key is logged only when Add reports it first seen, so a key that
	// read as new again would cost a log record on every scrape.

	// Arrange
	keys := testUnhandledKeys()

	// Act
	var firsts []bool
	for _, key := range []string{"a", "b", "a"} {
		firsts = append(firsts, keys.Add(key))
	}

	// Assert
	if want := []bool{true, true, false}; !slices.Equal(firsts, want) {
		t.Errorf("Add(a, b, a) reported %v, want %v", firsts, want)
	}
}

func TestTheUnhandledGaugeCountsDistinctKeys(t *testing.T) {
	// The names only reach the debug log, so the count has to be a metric:
	// otherwise drift after a Kea upgrade needs a restart at a higher log
	// level to discover.

	// Arrange
	keys := testUnhandledKeys()
	for _, key := range []string{"a", "b", "a"} {
		keys.Add(key)
	}
	counted := make(chan prometheus.Metric, 1)

	// Act
	keys.Emit(counted)

	// Assert
	if got := metricValue(t, <-counted); got != 2 {
		t.Errorf("gauge = %v, want 2 distinct keys", got)
	}
}

func TestConcurrentAddsCountEveryKeyOnce(t *testing.T) {
	// Overlapping scrapes add keys at the same time: an unsynchronised
	// write is what `go test -race` flags here, and a key counted twice or
	// lost shows in the gauge.

	// Arrange
	keys := testUnhandledKeys()
	const distinctKeys = 16
	counted := make(chan prometheus.Metric, 1)

	// Act
	var adding sync.WaitGroup
	for scraper := range 4 {
		adding.Go(func() {
			for key := range distinctKeys {
				keys.Add(fmt.Sprintf("key-%d", (key+scraper)%distinctKeys))
			}
		})
	}
	adding.Wait()
	keys.Emit(counted)

	// Assert
	if got := metricValue(t, <-counted); got != distinctKeys {
		t.Errorf("gauge = %v after concurrent adds, want %d distinct keys", got, distinctKeys)
	}
}

func TestTheUnhandledGaugeIsDescribedAsWhatItIsEmittedAs(t *testing.T) {
	// A pedantic registry fails a scrape whose metric was not described, so
	// the gauge described must be the one the count is emitted in.

	// Arrange
	keys := testUnhandledKeys()
	described := make(chan *prometheus.Desc, 1)
	counted := make(chan prometheus.Metric, 1)

	// Act
	keys.Describe(described)
	keys.Emit(counted)

	// Assert
	if desc, metric := <-described, <-counted; desc != metric.Desc() {
		t.Errorf("described %v, emitted %v", desc, metric.Desc())
	}
}
