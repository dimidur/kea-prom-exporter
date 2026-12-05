// Package scrape runs one scrape of Kea: a round of parts, each sending one
// control command and turning its reply into metrics, and the exporter's own
// report on how the round went. It also counts what Kea reports that a part
// cannot read.
package scrape

// What a part must provide to a round.
//
// One reason to change: what a round needs from a part.

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
)

// Part is one Kea command's part of a scrape: the command it sends, the
// metric families it exports, and the metrics a reply yields. A part emits
// const metrics from each reply rather than keeping registered gauges, so a
// label value Kea adds between releases needs no state to drift out of.
type Part interface {
	// Command is the control command the part sends.
	Command() string
	// Describe sends every metric family the part exports.
	Describe(out chan<- *prometheus.Desc)
	// Scrape sends command and the metrics its reply yields. It returns the
	// error if the command failed or its reply could not be read.
	Scrape(ctx context.Context, command BoundCommand, out chan<- prometheus.Metric) error
}
