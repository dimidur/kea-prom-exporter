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

func TestEveryStatisticZeroedUntilReportedIsExported(t *testing.T) {
	// A zero is sent as the metric the entry maps its statistic to, so an
	// entry zeroed but not exported would have no metric to send it as,
	// and every scrape that zeroed it would fail.

	// Arrange
	entries := subnetSuffixes

	// Act
	var unexported []string
	for suffix, entry := range entries {
		if entry.zeroUntilReported && entry.metric == nil {
			unexported = append(unexported, suffix)
		}
	}

	// Assert
	if len(unexported) != 0 {
		t.Errorf("subnetSuffixes zeroes %q until reported but exports none of them", unexported)
	}
}

func TestOnlyAllocationFailuresAreZeroedUntilReported(t *testing.T) {
	// --allocation-failure-zeros turns off every zero subnetSuffixes
	// declares, so a statistic of another metric marked for zeros would be
	// switched by a flag, and documented by a help, that name allocation
	// failures alone.

	// Arrange: the per-subnet allocation-failure metrics, written out.
	failureMetrics := []*statisticMetric{metricAllocFailBySubnetAndScope, metricAllocFailBySubnetAndCause}

	// Act
	var others []string
	for suffix, entry := range subnetSuffixes {
		if entry.zeroUntilReported && !slices.Contains(failureMetrics, entry.metric) {
			others = append(others, suffix)
		}
	}

	// Assert
	if len(others) != 0 {
		t.Errorf("subnetSuffixes zeroes %q until reported, which are not allocation failures", others)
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
