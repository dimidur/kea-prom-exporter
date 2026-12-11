package collecttest

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/logtest"
)

// Tests for logged_statistics.go: reading the unread statistics back from the
// log.

func TestLoggedUnhandledStatisticsReadsTheStatisticOfEachUnhandledRecord(t *testing.T) {
	// The unread statistics are read from the records whose message is the
	// unhandled-statistic message exactly, so a message reworded or extended
	// is not counted.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	logger.Debug("unhandled statistic; extend the statistics mapping to handle it", "statistic", "subnet[1].new")
	logger.Debug("unhandled statistic; reworded", "statistic", "subnet[1].reworded")
	logger.Debug("unhandled statistic; extend the statistics mapping to handle it, and more", "statistic", "subnet[1].extended")
	logger.Debug("statistic has no value; not exported this scrape", "statistic", "subnet[1].empty")

	// Act
	logged := LoggedUnhandledStatistics(records)

	// Assert
	if want := []string{"subnet[1].new"}; !slices.Equal(logged, want) {
		t.Errorf("LoggedUnhandledStatistics = %q, want %q", logged, want)
	}
}
