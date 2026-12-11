package collect

// Sending status-get and handing its reply to what reads it. One call's
// reply carries both Kea's report on the daemon and the HA hook's report,
// and both are exported.
//
// One reason to change: what is read from status-get, and by whom.

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// cmdStatusGet is Kea's control command that returns the daemon's status.
const cmdStatusGet = "status-get"

// statusScraper scrapes status-get. Make one with newStatusScraper; the zero
// value is not usable.
type statusScraper struct {
	// unhandled counts the fields of the reply that cannot be read, and the
	// states that are not known, the HA list's included.
	unhandled unhandledCounter
	// now reads the time Kea's times are reported relative to.
	now func() time.Time
}

// newStatusScraper returns the status-get scraper, counting each field it
// cannot read in unhandled and reading the time from now.
func newStatusScraper(unhandled unhandledCounter, now func() time.Time) statusScraper {
	return statusScraper{unhandled: unhandled, now: now}
}

// Command is the control command this scraper sends.
func (statusScraper) Command() string { return cmdStatusGet }

// Describe sends every metric family the scraper exports, its count of what
// it cannot read included.
func (s statusScraper) Describe(out chan<- *prometheus.Desc) {
	for _, family := range daemonFamilies {
		out <- family
	}
	s.unhandled.Describe(out)
	describeHA(out)
}

// Scrape sends status-get and the metrics its reply yields, logging to log.
// It returns the error if the command failed or its reply could not be
// read. A health field that cannot be read costs only its own metrics, and
// is counted; an HA list that cannot be read costs every HA metric and fails
// the command, but the daemon's health fields are still sent.
func (s statusScraper) Scrape(ctx context.Context, statusGet Command, out chan<- prometheus.Metric, log *slog.Logger) error {
	defer s.unhandled.Emit(out)
	arguments, err := decode[map[string]json.RawMessage](ctx, statusGet)
	if err != nil {
		return err
	}
	// Kea's times are as of its reply, which has just arrived.
	now := s.now()
	fieldNoter := unhandledStatusFieldNoter(s.unhandled, log)
	haErr := emitHA(out, arguments, fieldNoter)
	emitSockets(out, arguments, fieldNoter)
	emitService(out, arguments, fieldNoter)
	emitTimes(out, arguments, now, fieldNoter)
	emitThreading(out, arguments, fieldNoter)
	if haErr != nil {
		return fmt.Errorf("decode %s arguments: %w", cmdStatusGet, haErr)
	}
	return nil
}
