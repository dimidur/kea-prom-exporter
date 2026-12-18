//go:build compat

package main

// The compatibility check: the exporter against a running Kea. How to run it
// is in CONTRIBUTING.md, "Tests against a real Kea"; why it exists and when CI
// runs it is in docs/explanation/project.md, "Compatibility is checked against
// a real Kea". The Kea under test is the one startKea starts.

import (
	"context"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
)

// withoutOwnMetrics is contract without the families the exporter reports
// about itself beside each round, which a round of Kea does not yield.
func withoutOwnMetrics(t *testing.T, contract map[string]family) map[string]family {
	t.Helper()
	kept := maps.Clone(contract)
	for _, name := range promtest.DescribedNames(t, buildInfoGauge(testBuild)) {
		delete(kept, name)
	}
	return kept
}

func TestARealKeaMeetsWhatTheExporterDependsOn(t *testing.T) {
	// One scrape of the Kea under test, held to each property the exporter
	// depends on. Each subtest is one property; its name is what a failure
	// reports. Kea's replies are saved to t.ArtifactDir() as the exporter
	// parsed them.

	// Arrange
	settings := startKea(t)
	transport := recordingTransport{dir: t.ArtifactDir(), next: http.DefaultTransport}
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	runner := newKeaRoundRunner(settings, transport, logger, clocktest.Stopped)
	// The settings carry the exporter's --kea-timeout, the limit of a scrape
	// without Prometheus's header, so the round runs under what such a
	// scrape would get.
	ctx, cancel := context.WithTimeout(t.Context(), settings.Timeout)
	defer cancel()

	// Act
	families, err := runner.Gather(ctx)
	if err != nil {
		t.Fatalf("gather a round of this Kea: %v", err)
	}

	// Assert
	t.Run("kea_up", func(t *testing.T) {
		if got := promtest.SumOf(families, "kea_up"); got != 1 {
			t.Errorf("kea_up = %v, want 1: a control command failed against this Kea", got)
		}
	})
	t.Run("metric_set", func(t *testing.T) {
		assertExportsExactly(t, families, withoutOwnMetrics(t, withoutRelationshipMetrics(metricContract)))
	})
	t.Run("drop_reasons_sum_to_the_total", func(t *testing.T) {
		total := promtest.SumOf(families, "kea_dhcp4_packets_dropped_total")
		reasons := promtest.SumOf(families, "kea_dhcp4_packets_dropped_by_reason_total")
		if total == 0 {
			t.Fatal("Kea reports no dropped packets, so this property was not exercised; did the malformed packet reach it?")
		}
		if reasons != total {
			t.Errorf("drop reasons sum to %v but the total is %v", reasons, total)
		}
	})
	t.Run("every_statistic_is_known", func(t *testing.T) {
		if promtest.SumOf(families, "kea_up") != 1 {
			t.Fatal("a control command failed, so Kea's statistics may not have been read; this property was not exercised")
		}
		unhandled := collecttest.LoggedUnhandledStatistics(records)
		var unknown []string
		for _, key := range unhandled {
			if !slices.Contains(collecttest.UnmappedStatistics, collecttest.MaskIndexes(key)) {
				unknown = append(unknown, key)
			}
		}
		slices.Sort(unknown)
		if len(unknown) > 0 {
			t.Errorf("statistics the exporter cannot export and does not list in collecttest.UnmappedStatistics: %v", unknown)
		}
		// The check above reads the log, so it would pass with nothing logged.
		// The gauge counts the same statistics; agreeing with it shows the log
		// missed none.
		if got := promtest.SumOf(families, "kea_exporter_unhandled_statistics"); got != float64(len(unhandled)) {
			t.Errorf("kea_exporter_unhandled_statistics = %v, but %d statistics were logged as unhandled", got, len(unhandled))
		}
	})
	t.Run("every_status_field_is_known", func(t *testing.T) {
		// Every status-get field the exporter reads has the shape it expects
		// on this Kea, and every state it reports is one the exporter knows.
		if promtest.SumOf(families, "kea_up") != 1 {
			t.Fatal("a control command failed, so Kea's status may not have been read; this property was not exercised")
		}
		if got := promtest.SumOf(families, "kea_exporter_unhandled_status_fields"); got != 0 {
			fields := collecttest.LoggedUnhandledStatusFields(records)
			t.Errorf("kea_exporter_unhandled_status_fields = %v; logged as unhandled: %v", got, fields)
		}
	})
}
