// Package collect collects one round of metrics from Kea: it runs scrapers,
// each sending one control command and turning its reply into metrics, and
// reports on how the round went. It also counts what Kea reports that a
// scraper cannot read.
package collect

// The scraper: one Kea control command and the metrics its reply yields.
//
// One reason to change: what a scraper provides.

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
)

// Scraper sends one Kea control command and turns its reply into metrics:
// the command it sends, the metric families it exports, and the metrics a
// reply yields. A scraper emits const metrics from each reply rather than
// keeping registered gauges, so a label value Kea adds between releases
// needs no state to drift out of.
type Scraper interface {
	// Command is the control command the scraper sends.
	Command() string
	// Describe sends every metric family the scraper exports.
	Describe(out chan<- *prometheus.Desc)
	// Scrape sends command and the metrics its reply yields. It returns the
	// error if the command failed or its reply could not be read.
	Scrape(ctx context.Context, command BoundCommand, out chan<- prometheus.Metric) error
}
