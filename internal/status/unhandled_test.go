package status_test

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/scrape/scrapetest"
)

// Tests for unhandled.go: how a field of status-get that cannot be read is
// reported.

func TestAnUnhandledFieldIsCountedAndLoggedOnce(t *testing.T) {
	// A field the exporter cannot read costs one debug line for the
	// process's lifetime and one in the count, however many scrapes see it,
	// so drift after a Kea upgrade is alertable without flooding the log.

	// Arrange
	logger, logs := scrapetest.CapturingLogger(slog.LevelDebug)
	arguments := derived(t, func(arguments map[string]any) { arguments["dhcp-state"] = "x" })
	collector := scrapingWith(logger, arguments)

	// Act
	scrapetest.CollectAll(collector)
	families := scrapetest.Gather(t, collector)

	// Assert
	if got := scrapetest.SumOf(families, "kea_exporter_unhandled_status_fields"); got != 1 {
		t.Errorf("unhandled_status_fields = %v after two scrapes, want 1", got)
	}
	logged := scrapetest.LoggedKeys(logs.String(), "unhandled status field", "field")
	if want := []string{"dhcp-state"}; !slices.Equal(logged, want) {
		t.Errorf("logged %q, want %q once", logged, want)
	}
}
