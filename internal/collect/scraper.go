// Package collect collects one round of metrics from Kea: it runs scrapers,
// each sending one control command, turning its reply into metrics and
// noting what in it the exporter cannot read, and reports on how the round
// went. It holds the scrapers too, one per Kea control command.
package collect

// The scraper: one Kea control command and the metrics its reply yields.
//
// One reason to change: what a scraper provides.

import (
	"context"
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"
)

// scraper sends one Kea control command and turns its reply into metrics:
// the command it sends, the metric families it exports, and the metrics a
// reply yields. A scraper emits const metrics from each reply rather than
// keeping registered gauges, so a label value Kea adds between releases
// needs no state to drift out of.
type scraper interface {
	// CommandName is the control command the scraper sends.
	CommandName() string
	// Describe sends every metric family the scraper exports.
	Describe(out chan<- *prometheus.Desc)
	// Scrape sends request and the metrics its reply yields, logging to
	// log. It returns the error if the command failed or its reply could
	// not be read.
	Scrape(ctx context.Context, request command, out chan<- prometheus.Metric, log *slog.Logger) error
}
