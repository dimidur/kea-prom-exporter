package stats

// How a statistic that cannot be read is reported: counted, and logged.
//
// One reason to change: how a statistic that cannot be read is reported.

import (
	"log/slog"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
)

// newUnhandled returns a count of the statistics that cannot be read, each
// logged to log the first time it is noted.
func newUnhandled(log *slog.Logger) *collect.UnhandledKeys {
	return collect.NewUnhandledKeys(unhandledStatistics, log,
		"unhandled statistic; extend the statistics mapping to handle it", "statistic")
}
