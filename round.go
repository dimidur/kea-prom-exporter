package main

// Which parts make up a scrape round, and in what order.
//
// One reason to change: a part is added to, dropped from, or replaced in the
// round.

import (
	"log/slog"

	"github.com/dimidur/kea-prom-exporter/internal/scrape"
	"github.com/dimidur/kea-prom-exporter/internal/stats"
	"github.com/dimidur/kea-prom-exporter/internal/status"
)

// roundParts builds every part of a scrape, in the order their commands are
// sent, each logging to log. The number of parts is the number of commands a
// scrape sends, which the longest scrape and the --kea-timeout help are
// counted in.
var roundParts = []func(log *slog.Logger) scrape.Part{
	stats.NewPart,
	func(*slog.Logger) scrape.Part { return status.NewPart() },
}

// newCollector returns the collector that scrapes caller with every part of
// roundParts, reporting on its own work through report.
func newCollector(caller scrape.Caller, report scrape.SelfReport) *scrape.Collector {
	parts := make([]scrape.Part, 0, len(roundParts))
	for _, newPart := range roundParts {
		parts = append(parts, newPart(report.Log))
	}
	return scrape.NewCollector(caller, parts, report)
}
