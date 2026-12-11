package collect_test

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
)

// Tests for status_unhandled.go: how a field of status-get that cannot be
// read is reported.

func TestAnUnhandledFieldIsCountedAndLoggedOnce(t *testing.T) {
	// A field the exporter cannot read costs one debug line for the
	// process's lifetime and one in the count, however many scrapes see it,
	// so drift after a Kea upgrade is alertable without flooding the log.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	arguments := derivedStatus(t, func(arguments map[string]any) { arguments["dhcp-state"] = "x" })
	collector := statusCollectorLoggingTo(logger, arguments)

	// Act
	promtest.CollectAll(collector)
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.SumOf(families, "kea_exporter_unhandled_status_fields"); got != 1 {
		t.Errorf("unhandled_status_fields = %v after two scrapes, want 1", got)
	}
	logged := collecttest.LoggedUnhandledStatusFields(records)
	if want := []string{"dhcp-state"}; !slices.Equal(logged, want) {
		t.Errorf("logged %q, want %q once", logged, want)
	}
}
