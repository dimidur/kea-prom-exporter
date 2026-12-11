package collect

import (
	"maps"
	"slices"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// Tests for statistics_mapping.go: which statistic is exported as which metric.

func TestTheLabelsOfEveryEntryFitItsMetric(t *testing.T) {
	// MustNewConstMetric panics when the label count disagrees with the
	// metric, which fails every scrape that reaches the statistic rather
	// than producing one bad metric. Every entry of every table is checked,
	// so a statistic absent from the captures is covered too: one key for
	// every entry, as Kea would report it.
	keys := slices.Collect(maps.Keys(exactStatisticNames))
	for suffix := range subnetSuffixes {
		keys = append(keys, "subnet[1]."+suffix)
	}
	for suffix := range packetSuffixes {
		keys = append(keys, "pkt4-discover"+suffix)
	}

	for _, key := range keys {
		t.Run(key, func(t *testing.T) {
			// Arrange
			statistic := key

			// Act
			got := classifyStatistic(statistic)

			// Assert
			if got.treatment != statisticTreatmentExported {
				return
			}
			// Ask client_golang directly rather than parsing Desc.String():
			// NewConstMetric returns exactly the error MustNewConstMetric
			// panics on, so this is the real failure mode rather than a
			// rendering of it.
			if _, err := prometheus.NewConstMetric(got.metric.desc, got.metric.typ, 0, got.labels...); err != nil {
				t.Errorf("%q yields labels %#v that its metric rejects: %v", statistic, got.labels, err)
			}
		})
	}
}

func TestExportedStatisticMetricsAreEachMetricOnceInOrderOfName(t *testing.T) {
	// The scraper describes these, so the order is stable from run to run, and
	// a metric two entries share is described once.

	// Arrange: a metric only entries with fixed labels export, two of them.
	shared := metricAllocFailByCause

	// Act
	metrics := exportedStatisticMetrics()

	// Assert
	var names []string
	for _, exported := range metrics {
		names = append(names, exported.name)
	}
	if !slices.IsSorted(names) || len(slices.Compact(slices.Clone(names))) != len(names) {
		t.Errorf("exportedStatisticMetrics = %v, want each name once, sorted", names)
	}
	if !slices.Contains(metrics, shared) {
		t.Errorf("exportedStatisticMetrics leaves out %s, which only entries with fixed labels export", shared.name)
	}
}
