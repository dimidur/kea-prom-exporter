package scrapetest

import (
	"errors"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/tbtest"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// Tests for read.go: reading the metrics a scrape left.

// fixedCollector sends the metrics it holds, described by families.
type fixedCollector struct {
	families []*prometheus.Desc
	metrics  []prometheus.Metric
}

// Describe sends families.
func (c fixedCollector) Describe(out chan<- *prometheus.Desc) {
	for _, desc := range c.families {
		out <- desc
	}
}

// Collect sends metrics.
func (c fixedCollector) Collect(out chan<- prometheus.Metric) {
	for _, metric := range c.metrics {
		out <- metric
	}
}

// byType is one counter family with two series, keyed by a "type" label.
func byType() fixedCollector {
	desc := prometheus.NewDesc("test_total", "Test series.", []string{"type"}, nil)
	return fixedCollector{
		families: []*prometheus.Desc{desc},
		metrics: []prometheus.Metric{
			prometheus.MustNewConstMetric(desc, prometheus.CounterValue, 2, "a"),
			prometheus.MustNewConstMetric(desc, prometheus.CounterValue, 3, "b"),
		},
	}
}

func TestReadersSeeEverySeriesOfAFamily(t *testing.T) {
	// A test reads a family as its total, its number of series, its series
	// by label, or the metrics one collection sent.

	// Arrange
	source := byType()

	// Act
	families := Gather(t, source)

	// Assert
	if got := SumFamily(t, source, "test_total"); got != 5 {
		t.Errorf("SumFamily = %v, want 5", got)
	}
	if got := ValuesByLabel(families, "test_total", "type"); got["a"] != 2 || got["b"] != 3 || len(got) != 2 {
		t.Errorf("ValuesByLabel = %v, want a:2 b:3", got)
	}
	if got := SumOf(families, "absent_total"); got != 0 {
		t.Errorf("SumOf an absent family = %v, want 0", got)
	}
	if size, absent := FamilySize(families, "test_total"), FamilySize(families, "absent_total"); size != 2 || absent != 0 {
		t.Errorf("FamilySize = %d, and %d for an absent family, want 2 and 0", size, absent)
	}
	collected := CollectAll(source)
	var last dto.Metric
	if len(collected) != 2 || collected[1].Write(&last) != nil || SampleValue(&last) != 3 {
		t.Errorf("CollectAll = %d metrics, want both series in order", len(collected))
	}
}

func TestFamilyMetricsStopsWhenTheReaderDoes(t *testing.T) {
	// A range loop that breaks early must not be fed another series.

	// Arrange
	families := Gather(t, byType())

	// Act
	var read int
	for range FamilyMetrics(families, "test_total") {
		read++
		break
	}

	// Assert
	if read != 1 {
		t.Errorf("read %d series after breaking on the first, want 1", read)
	}
}

func TestReadersFailTheTestOnWhatTheyCannotRead(t *testing.T) {
	// A source a registry refuses, or a scrape that fails, is a failed test,
	// not an empty result.
	desc := prometheus.NewDesc("test_total", "Test series.", nil, nil)
	invalid := prometheus.NewInvalidMetric(desc, errors.New("broken"))
	readers := map[string]func(testing.TB){
		"a source registered twice": func(tb testing.TB) { Gather(tb, byType(), byType()) },
		"a failing scrape": func(tb testing.TB) {
			Gather(tb, fixedCollector{families: []*prometheus.Desc{desc}, metrics: []prometheus.Metric{invalid}})
		},
	}
	for name, read := range readers {
		t.Run(name, func(t *testing.T) {
			// Arrange
			recorder := &tbtest.Recording{TB: t}

			// Act
			read(recorder)

			// Assert
			if len(recorder.Failures) == 0 {
				t.Error("the reader did not fail the test")
			}
		})
	}
}
