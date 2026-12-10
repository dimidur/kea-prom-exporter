// Package status scrapes Kea's status-get: one call whose reply carries both
// Kea's report on the daemon and the HA hook's report, read by internal/ha.
package status

// Sending status-get and handing its reply to what reads it.
//
// One reason to change: what is read from status-get, and by whom.

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/control"
	"github.com/dimidur/kea-prom-exporter/internal/ha"
	"github.com/dimidur/kea-prom-exporter/internal/unhandled"
	"github.com/prometheus/client_golang/prometheus"
)

// cmdStatusGet is Kea's control command that returns the daemon's status.
const cmdStatusGet = "status-get"

// Scraper scrapes status-get. Make one with NewScraper; the zero value is
// not usable.
type Scraper struct {
	// unhandled counts the fields of the reply that cannot be read, and the
	// states that are not known, the HA list's included.
	unhandled *unhandled.Keys
	// now reads the time Kea's times are reported relative to.
	now func() time.Time
}

// NewScraper returns the status-get scraper, logging each field it cannot
// read to log, once, and reading the time from now.
func NewScraper(log *slog.Logger, now func() time.Time) Scraper {
	return Scraper{unhandled: newUnhandled(log), now: now}
}

// Command is the control command this scraper sends.
func (Scraper) Command() string { return cmdStatusGet }

// Describe sends every metric family the scraper exports.
func (Scraper) Describe(out chan<- *prometheus.Desc) {
	for _, family := range healthFamilies {
		out <- family
	}
	ha.Describe(out)
}

// Scrape sends status-get and the metrics its reply yields. It returns the
// error if the command failed or its reply could not be read. A health field
// that cannot be read costs only its own metrics, and is counted; an HA list
// that cannot be read costs every HA metric and fails the command, but the
// daemon's health fields are still sent.
func (s Scraper) Scrape(ctx context.Context, statusGet control.Command, out chan<- prometheus.Metric) error {
	defer s.unhandled.Emit(out)
	arguments, err := control.Send[map[string]json.RawMessage](ctx, statusGet)
	if err != nil {
		return err
	}
	// Kea's times are as of its reply, which has just arrived.
	now := s.now()
	haErr := ha.Emit(out, arguments, s.unhandled)
	emitSockets(out, arguments, s.unhandled)
	emitService(out, arguments, s.unhandled)
	emitTimes(out, arguments, now, s.unhandled)
	emitThreading(out, arguments, s.unhandled)
	if haErr != nil {
		return fmt.Errorf("decode %s arguments: %w", cmdStatusGet, haErr)
	}
	return nil
}
