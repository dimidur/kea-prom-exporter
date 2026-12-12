package collect

import (
	"log/slog"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for unhandled_kind.go: a kind of key that cannot be read, counted in
// its gauge and logged the first time.

func TestAnUnhandledKeyIsCountedInItsKindsGaugeAndLoggedOnce(t *testing.T) {
	// A key the exporter cannot read reaches its kind's gauge, the one an
	// alert on that kind of drift watches, and the debug log once, however
	// many times it is noted, so drift after a Kea upgrade is alertable
	// without flooding the log. Each kind logs under the message and
	// attribute that tell the reader what to extend.
	tests := []struct {
		name               string
		kind               unhandledKind
		key                string
		message, attribute string
	}{
		{"a statistic", unhandledStatistics, "subnet[1].new",
			"unhandled statistic; extend the statistics mapping to handle it", "statistic"},
		{"a status field", unhandledStatusFields, "dhcp-state",
			"unhandled status field; extend the status-get reading to handle it", "field"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			logger, records := logtest.CapturingLogger(slog.LevelDebug)
			counter := testCase.kind.newCounter()
			unhandled := testCase.kind.newNoter(counter, logger)
			counted := make(chan prometheus.Metric, 1)

			// Act
			unhandled.Note(testCase.key)
			unhandled.Note(testCase.key)
			counter.Emit(counted)

			// Assert
			metric := <-counted
			if value := promtest.Value(t, metric); metric.Desc() != testCase.kind.gauge || value != 1 {
				t.Errorf("emitted %v at %v, want %v at 1", metric.Desc(), value, testCase.kind.gauge)
			}
			kept := records.All()
			if len(kept) != 1 || !records.Has(slog.LevelDebug, testCase.message, slog.String(testCase.attribute, testCase.key)) {
				t.Errorf("logged %+v, want %s once at debug", kept, testCase.key)
			}
		})
	}
}
