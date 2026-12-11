package collect

import (
	"log/slog"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for statistics_unhandled.go: how a statistic that cannot be read is
// reported.

func TestAnUnhandledStatisticIsCountedAndLoggedOnce(t *testing.T) {
	// A statistic a later Kea adds reaches kea_exporter_unhandled_statistics,
	// the gauge an alert on statistics drift watches, and the debug log once,
	// under the message and attribute that tell the reader to extend the
	// statistics mapping.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	unhandled := newUnhandledStatistics()
	noter := unhandledStatisticNoter(unhandled, logger)
	counted := make(chan prometheus.Metric, 1)

	// Act
	noter.Note("subnet[1].new")
	noter.Note("subnet[1].new")
	unhandled.Emit(counted)

	// Assert
	metric := <-counted
	if metric.Desc() != unhandledStatistics || metricValue(t, metric) != 1 {
		t.Errorf("emitted %v at %v, want kea_exporter_unhandled_statistics at 1", metric.Desc(), metricValue(t, metric))
	}
	kept := records.All()
	if len(kept) != 1 || !records.Has(slog.LevelDebug, "unhandled statistic; extend the statistics mapping to handle it",
		slog.String("statistic", "subnet[1].new")) {
		t.Errorf("logged %+v, want the statistic once at debug", kept)
	}
}
