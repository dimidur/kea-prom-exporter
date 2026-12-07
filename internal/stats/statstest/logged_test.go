package statstest

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
)

// Tests for logged.go: reading the unread statistics back from the log.

func TestLoggedUnhandledReadsTheStatisticOfEachUnhandledLine(t *testing.T) {
	// The unread statistics are read from the lines whose message is the
	// unhandled-statistic message exactly, so a message reworded or extended
	// is not counted.

	// Arrange
	logger, logs := collecttest.CapturingLogger(slog.LevelDebug)
	logger.Debug("unhandled statistic; extend the statistics mapping to handle it", "statistic", "subnet[1].new")
	logger.Debug("unhandled statistic; reworded", "statistic", "subnet[1].reworded")
	logger.Debug("unhandled statistic; extend the statistics mapping to handle it, and more", "statistic", "subnet[1].extended")
	logger.Debug("statistic has no value; not exported this scrape", "statistic", "subnet[1].empty")

	// Act
	logged := LoggedUnhandled(logs.String())

	// Assert
	if want := []string{"subnet[1].new"}; !slices.Equal(logged, want) {
		t.Errorf("LoggedUnhandled = %q, want %q", logged, want)
	}
}
