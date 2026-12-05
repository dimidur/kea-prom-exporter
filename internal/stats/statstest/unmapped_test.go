package statstest

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/scrape/scrapetest"
)

// Tests for unmapped.go: the mapping's gaps, as a test sees them.

func TestUnmappedFormWritesEveryIndexAsN(t *testing.T) {
	// UnmappedStatistics lists a per-subnet or per-pool statistic once, not
	// once per subnet, so every index is written the same way.

	// Arrange
	const key = "subnet[12].pool[0].some-statistic"

	// Act
	got := UnmappedForm(key)

	// Assert
	if want := "subnet[N].pool[N].some-statistic"; got != want {
		t.Errorf("UnmappedForm = %q, want %q", got, want)
	}
}

func TestLoggedUnhandledReadsTheStatisticOfEachUnhandledLine(t *testing.T) {
	// A scrape names a statistic it could not read only in the debug log,
	// so that is where a test reads it back, and only from those lines.

	// Arrange
	logger, logs := scrapetest.CapturingLogger(slog.LevelDebug)
	logger.Debug("unhandled statistic; extend the statistics mapping to handle it", "statistic", "subnet[1].new")
	logger.Debug("statistic has no value; not exported this scrape", "statistic", "subnet[1].empty")

	// Act
	logged := LoggedUnhandled(logs.String())

	// Assert
	if want := []string{"subnet[1].new"}; !slices.Equal(logged, want) {
		t.Errorf("LoggedUnhandled = %q, want %q", logged, want)
	}
}
