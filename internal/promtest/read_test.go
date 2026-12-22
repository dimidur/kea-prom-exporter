package promtest

import (
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/tbtest"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// Tests for read.go: reading the metrics a scrape left, and one collected
// metric.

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

func TestReadersSeeEverySeriesOfAGatheredFamily(t *testing.T) {
	// A test reads a gathered family as its total, its number of series or
	// its series by label; a family the scrape did not send reads as empty.

	// Arrange
	families := Gather(t, byType())

	// Act
	total, absentTotal := SumOf(families, "test_total"), SumOf(families, "absent_total")
	size, absentSize := FamilySize(families, "test_total"), FamilySize(families, "absent_total")
	byLabel := ValuesByLabel(families, "test_total", "type")
	labels, absentLabels := LabelValues(families, "test_total", "type"), LabelValues(families, "test_total", "absent")

	// Assert
	if total != 5 || absentTotal != 0 {
		t.Errorf("SumOf = %v, and %v for an absent family, want 5 and 0", total, absentTotal)
	}
	if size != 2 || absentSize != 0 {
		t.Errorf("FamilySize = %d, and %d for an absent family, want 2 and 0", size, absentSize)
	}
	if byLabel["a"] != 2 || byLabel["b"] != 3 || len(byLabel) != 2 {
		t.Errorf("ValuesByLabel = %v, want a:2 b:3", byLabel)
	}
	if !slices.Equal(labels, []string{"a", "b"}) || absentLabels != nil {
		t.Errorf("LabelValues = %v, and %v for a label no series has, want [a b] and none", labels, absentLabels)
	}
}

func TestSumGatheredTotalsAFamilyOfOneScrape(t *testing.T) {
	// A test totals one family of a source without gathering it first.

	// Arrange
	source := byType()

	// Act
	got := SumGathered(t, source, "test_total")

	// Assert
	if got != 5 {
		t.Errorf("SumGathered = %v, want 5", got)
	}
}

func TestCollectAllReturnsEveryMetricInTheOrderSent(t *testing.T) {
	// A test reads the metrics one collection sent, unsorted by a registry.

	// Arrange
	source := byType()

	// Act
	collected := CollectAll(source)

	// Assert
	var last dto.Metric
	if len(collected) != 2 || collected[1].Write(&last) != nil || SampleValue(&last) != 3 {
		t.Errorf("CollectAll = %d metrics, want both series in order", len(collected))
	}
}

func TestLabelsAreThoseOfTheSeries(t *testing.T) {
	// A test reads the labels of a series by name, to check several on one
	// series.

	// Arrange
	families := Gather(t, byType())

	// Act
	var got []map[string]string
	for metric := range FamilyMetrics(families, "test_total") {
		got = append(got, Labels(metric))
	}

	// Assert
	want := []map[string]string{{"type": "a"}, {"type": "b"}}
	if !slices.EqualFunc(got, want, maps.Equal) {
		t.Errorf("Labels = %v, want %v", got, want)
	}
}

func TestAMetricReadsAsARegistryWouldWriteIt(t *testing.T) {
	// A test that holds one collected metric, not a scrape, reads its value
	// and labels as they would be exported.

	// Arrange
	desc := prometheus.NewDesc("test_total", "Test series.", []string{"type"}, nil)
	metric := prometheus.MustNewConstMetric(desc, prometheus.CounterValue, 3, "a")

	// Act
	written := Written(t, metric)
	value := Value(t, metric)

	// Assert
	if got := Labels(written); !maps.Equal(got, map[string]string{"type": "a"}) {
		t.Errorf("Labels(Written) = %v, want type a", got)
	}
	if value != 3 {
		t.Errorf("Value = %v, want 3", value)
	}
}

func TestSeriesAreTheNamedFamiliesWithoutHelpOrType(t *testing.T) {
	// A test compares the series a scrape sent, as text, without restating
	// each family's help and type; a family the scrape did not send gives no
	// line, so the comparison fails on it.

	// Arrange
	families := Gather(t, byType())

	// Act
	named, absent := Series(t, families, "test_total"), Series(t, families, "absent_total")

	// Assert
	if want := "test_total{type=\"a\"} 2\ntest_total{type=\"b\"} 3\n"; named != want {
		t.Errorf("Series = %q, want %q", named, want)
	}
	if absent != "" {
		t.Errorf("Series of an absent family = %q, want nothing", absent)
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
	// A source a registry refuses, a scrape that fails, a metric that cannot
	// be written, or a family the text format cannot write is a failed test,
	// not an empty result.
	desc := prometheus.NewDesc("test_total", "Test series.", nil, nil)
	invalid := prometheus.NewInvalidMetric(desc, errors.New("broken"))
	unwritableName := "broken_total"
	// A counter family whose series carries no counter value.
	unwritable := &dto.MetricFamily{Name: &unwritableName, Metric: []*dto.Metric{{}}}
	readers := map[string]func(testing.TB){
		"a source registered twice": func(tb testing.TB) { Gather(tb, byType(), byType()) },
		"a failing scrape": func(tb testing.TB) {
			Gather(tb, fixedCollector{families: []*prometheus.Desc{desc}, metrics: []prometheus.Metric{invalid}})
		},
		"a metric that cannot be written": func(tb testing.TB) { Value(tb, invalid) },
		"a family the text format cannot write": func(tb testing.TB) {
			Series(tb, []*dto.MetricFamily{unwritable}, unwritableName)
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
