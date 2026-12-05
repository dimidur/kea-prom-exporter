// Package status is the status-get part of a scrape: one call to Kea's
// status-get, whose reply carries both Kea's report on the daemon and the HA
// hook's report, read by internal/ha.
package status

// Sending status-get and handing its reply to what reads it.
//
// One reason to change: what is read from status-get, and by whom.

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/dimidur/kea-prom-exporter/internal/ha"
	"github.com/dimidur/kea-prom-exporter/internal/scrape"
	"github.com/prometheus/client_golang/prometheus"
)

// cmdStatusGet is the control command this part sends.
const cmdStatusGet = "status-get"

// part is the status-get part of a scrape.
type part struct {
	// unhandled counts the daemon's fields of the reply the part cannot
	// read.
	unhandled *scrape.UnhandledKeys
}

// NewPart returns the status-get part of a scrape, logging each field it
// cannot read to log, once.
func NewPart(log *slog.Logger) scrape.Part {
	return part{unhandled: &scrape.UnhandledKeys{
		Gauge:     unhandledFields,
		Log:       log,
		Message:   "unhandled status field; extend the status-get reading to handle it",
		Attribute: "field",
	}}
}

// Command is the control command this part sends.
func (part) Command() string { return cmdStatusGet }

// Describe sends every metric family the part exports.
func (part) Describe(out chan<- *prometheus.Desc) {
	for _, family := range healthFamilies {
		out <- family
	}
	ha.Describe(out)
}

// Scrape sends status-get and the metrics its reply yields. It returns the
// error if the command failed or its reply could not be read; a health field
// that cannot be read costs only its own metrics, and is counted.
func (p part) Scrape(ctx context.Context, statusGet scrape.BoundCommand, out chan<- prometheus.Metric) error {
	defer p.unhandled.Emit(out)
	arguments, err := scrape.Send[map[string]json.RawMessage](ctx, statusGet)
	if err != nil {
		return err
	}
	if err := ha.Emit(out, arguments); err != nil {
		return fmt.Errorf("decode %s arguments: %w", cmdStatusGet, err)
	}
	emitSockets(out, arguments, p.unhandled)
	emitService(out, arguments, p.unhandled)
	return nil
}
