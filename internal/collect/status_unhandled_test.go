package collect

import (
	"log/slog"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for status_unhandled.go: how a field of status-get that cannot be
// read is reported.

func TestAnUnhandledFieldIsCountedAndLoggedOnce(t *testing.T) {
	// A field the exporter cannot read costs one debug line for the
	// process's lifetime and one in kea_exporter_unhandled_status_fields,
	// however many times it is noted, so drift after a Kea upgrade is
	// alertable without flooding the log.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	unhandled := newUnhandledStatusFields()
	noter := unhandledStatusFieldNoter(unhandled, logger)
	counted := make(chan prometheus.Metric, 1)

	// Act
	noter.Note("dhcp-state")
	noter.Note("dhcp-state")
	unhandled.Emit(counted)

	// Assert
	metric := <-counted
	if metric.Desc() != unhandledStatusFields || metricValue(t, metric) != 1 {
		t.Errorf("emitted %v at %v, want kea_exporter_unhandled_status_fields at 1", metric.Desc(), metricValue(t, metric))
	}
	kept := records.All()
	if len(kept) != 1 || !records.Has(slog.LevelDebug, "unhandled status field; extend the status-get reading to handle it",
		slog.String("field", "dhcp-state")) {
		t.Errorf("logged %+v, want the field once at debug", kept)
	}
}
