//go:build compat

package main

// The compatibility check: the exporter against a running Kea. How to run it
// is in CONTRIBUTING.md, "Tests against a real Kea"; why it exists and when CI
// runs it is in docs/explanation/project.md, "Compatibility is checked against
// a real Kea". The Kea under test is the one .github/compat/kea.sh starts.

import (
	"log/slog"
	"net/http"
	"os"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
)

// compatSettings are the settings for the Kea under test, from the
// environment.
func compatSettings(t *testing.T) kea.Settings {
	t.Helper()
	setting := func(name string) string {
		value := os.Getenv(name)
		if value == "" {
			t.Fatalf("%s is not set; the compat tests need a running Kea", name)
		}
		return value
	}
	_, opts := parsedOptions(t,
		"--kea-url="+setting("KEA_COMPAT_URL"),
		"--kea-user="+setting("KEA_COMPAT_USER"),
		"--kea-password="+setting("KEA_COMPAT_PASSWORD"),
		"--kea-timeout=5s")
	settings, err := opts.keaSettings(os.ReadFile)
	if err != nil {
		t.Fatalf("the compat settings are refused: %v", err)
	}
	return settings
}

func TestARealKeaMeetsWhatTheExporterDependsOn(t *testing.T) {
	// One scrape of the Kea under test, held to each property the exporter
	// depends on. Each subtest is one property; its name is what a failure
	// reports.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	collector := keaCollector(kea.NewClient(compatSettings(t), http.DefaultTransport), logger, clocktest.Stopped)

	// Act
	families := promtest.Gather(t, collector, buildInfoGauge(testBuild))

	// Assert
	t.Run("kea_up", func(t *testing.T) {
		if got := promtest.SumOf(families, "kea_up"); got != 1 {
			t.Errorf("kea_up = %v, want 1: a control command failed against this Kea", got)
		}
	})
	t.Run("metric_set", func(t *testing.T) {
		assertExportsExactly(t, families, withoutRelationshipMetrics(metricContract))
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
