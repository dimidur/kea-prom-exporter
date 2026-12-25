// Package collect collects one round of metrics from Kea: it runs scrapers,
// each sending the Kea control commands it declares, turning their replies
// into metrics and noting what in them the exporter cannot read, and
// reports on how the round and each command went. It holds the scrapers
// too.
package collect

// The scraper: the Kea control commands it sends and the metrics their
// replies yield.
//
// One reason to change: what a scraper provides.

import (
	"context"
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"
)

// scraper sends Kea control commands and turns their replies into metrics:
// the commands it may send, the metric families it exports, and the metrics
// the replies yield. A scraper emits const metrics from each reply rather
// than keeping registered gauges, so a label value Kea adds between releases
// needs no state to drift out of.
type scraper interface {
	// Commands are the control commands the scraper may send, the same on
	// every call.
	Commands() []string
	// Describe sends every metric family the scraper exports.
	Describe(out chan<- *prometheus.Desc)
	// Scrape sends its commands through recorder and the metrics their
	// replies yield, logging to log. It reports to recorder each command
	// whose reply it could not read, with Fail, and each whose metrics read
	// last it sent in place of new ones, with Stale; recorder records the
	// rest. readings is what the round's replies have said so far, which it
	// reads and adds to. It returns the read of the round it can stop
	// between calls, holding that read's slot, and leaves its calls and its
	// metrics to the read; it returns nil, having sent its metrics, when it
	// has none.
	Scrape(ctx context.Context, recorder *outcomeRecorder, readings *roundReadings, out chan<- prometheus.Metric, log *slog.Logger) pagedRead
}
