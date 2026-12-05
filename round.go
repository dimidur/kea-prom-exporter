package main

// Which parts make up a scrape round, and in what order.
//
// One reason to change: a part is added to, dropped from, or replaced in the
// round.

import (
	"log/slog"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/scrape"
	"github.com/dimidur/kea-prom-exporter/internal/stats"
	"github.com/dimidur/kea-prom-exporter/internal/status"
)

// roundParts builds every part of a scrape, in the order their commands are
// sent, each logging to log; a part that reports times reads the scrape time
// from now. The number of parts is the number of commands a scrape sends,
// which the longest scrape and the --kea-timeout help are counted in.
var roundParts = []func(log *slog.Logger, now func() time.Time) scrape.Part{
	func(log *slog.Logger, _ func() time.Time) scrape.Part { return stats.NewPart(log) },
	status.NewPart,
}

// newCollector returns the collector that scrapes caller with every part of
// roundParts, reporting on its own work through report.
func newCollector(caller scrape.Caller, report scrape.SelfReport) *scrape.Collector {
	parts := make([]scrape.Part, 0, len(roundParts))
	for _, newPart := range roundParts {
		parts = append(parts, newPart(report.Log, report.Now))
	}
	return scrape.NewCollector(caller, parts, report)
}
