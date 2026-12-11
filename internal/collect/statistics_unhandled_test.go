package collect_test

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
)

// Tests for statistics_unhandled.go: how a statistic that cannot be read is
// reported.

func TestUnhandledStatisticsAreCountedAndLoggedOnce(t *testing.T) {
	// Statistics a later Kea adds reach kea_exporter_unhandled_statistics
	// one per key, and the debug log once per key over repeated scrapes; the
	// gauge agreeing with the log shows neither missed one.

	// Arrange: the supported Kea reports nothing unmapped, so the drift is the
	// statistics a later release might add.
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	collector := statisticsCollectorLoggingTo(logger, keatest.DriftedStatistics(t))
	const scrapes = 3

	// Act
	for range scrapes - 1 {
		promtest.CollectAll(collector)
	}
	families := promtest.Gather(t, collector)

	// Assert
	counted := promtest.SumOf(families, "kea_exporter_unhandled_statistics")
	if counted != float64(len(keatest.FutureStatistics)) {
		t.Errorf("kea_exporter_unhandled_statistics = %v, want %d, one per unknown key", counted, len(keatest.FutureStatistics))
	}
	logged := slices.Sorted(slices.Values(collecttest.LoggedUnhandledStatistics(records)))
	if want := slices.Sorted(slices.Values(keatest.FutureStatistics)); !slices.Equal(logged, want) {
		t.Errorf("logged unhandled statistics %v over %d scrapes, want each of %v once", logged, scrapes, want)
	}
}
