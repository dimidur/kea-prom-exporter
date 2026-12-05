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

	"github.com/dimidur/kea-prom-exporter/internal/ha"
	"github.com/dimidur/kea-prom-exporter/internal/scrape"
	"github.com/prometheus/client_golang/prometheus"
)

// cmdStatusGet is the control command this part sends.
const cmdStatusGet = "status-get"

// part is the status-get part of a scrape.
type part struct{}

// NewPart returns the status-get part of a scrape.
func NewPart() scrape.Part { return part{} }

// Command is the control command this part sends.
func (part) Command() string { return cmdStatusGet }

// Describe sends every metric family the part exports.
func (part) Describe(out chan<- *prometheus.Desc) { ha.Describe(out) }

// Scrape sends status-get and the metrics its reply yields. It returns the
// error if the command failed or its reply could not be read.
func (part) Scrape(ctx context.Context, statusGet scrape.BoundCommand, out chan<- prometheus.Metric) error {
	arguments, err := scrape.Send[map[string]json.RawMessage](ctx, statusGet)
	if err != nil {
		return err
	}
	if err := ha.Emit(out, arguments); err != nil {
		return fmt.Errorf("decode %s arguments: %w", cmdStatusGet, err)
	}
	return nil
}
