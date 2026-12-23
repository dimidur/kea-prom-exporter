package collect

// Sending status-get and handing its reply to what reads it. One call's
// reply carries both Kea's report on the daemon and the HA hook's report,
// and both are exported.
//
// One reason to change: what is read from status-get, and by whom.

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// cmdStatusGet is Kea's control command that returns the daemon's status.
const cmdStatusGet = "status-get"

// statusScraper scrapes status-get. Make one with newStatusScraper; the zero
// value is not usable.
type statusScraper struct {
	// counter counts the fields of the reply that cannot be read, and the
	// states that are not known, the HA list's included.
	counter unhandledCounter
	// now reads the time Kea's times are reported relative to.
	now func() time.Time
}

// newStatusScraper returns the status-get scraper, counting each field it
// cannot read in counter and reading the time from now.
func newStatusScraper(counter unhandledCounter, now func() time.Time) statusScraper {
	return statusScraper{counter: counter, now: now}
}

// Commands is status-get, the control command this scraper sends.
func (statusScraper) Commands() []string { return []string{cmdStatusGet} }

// Describe sends every metric family the scraper exports, its count of what
// it cannot read included.
func (s statusScraper) Describe(out chan<- *prometheus.Desc) {
	for _, family := range daemonFamilies {
		out <- family
	}
	s.counter.Describe(out)
	describeHA(out)
}

// Scrape sends status-get through recorder and the metrics its reply
// yields, logging to log. A reply that cannot be read fails the command. A
// health field that cannot be read costs only its own metrics, and is
// counted; an HA list that cannot be read costs every HA metric and fails
// the command, but the daemon's health fields are still sent.
func (s statusScraper) Scrape(ctx context.Context, recorder *outcomeRecorder, out chan<- prometheus.Metric, log *slog.Logger) {
	s.scrapeReturningHAList(ctx, recorder, out, log)
}

// scrapeReturningHAList sends status-get and the metrics its reply yields as
// Scrape does, and returns the reply's HA list, with read false when
// status-get failed or its HA list could not be read.
func (s statusScraper) scrapeReturningHAList(ctx context.Context, recorder *outcomeRecorder, out chan<- prometheus.Metric, log *slog.Logger) (relationships []relationship, read bool) {
	defer s.counter.Emit(out)
	arguments, err := decode[map[string]json.RawMessage](ctx, recorder, cmdStatusGet)
	if err != nil {
		return nil, false
	}
	// Kea's times are as of its reply, which has just arrived.
	now := s.now()
	unhandled := unhandledStatusFields.newNoter(s.counter, log)
	relationships, haErr := emitHA(out, arguments, unhandled)
	emitSockets(out, arguments, unhandled)
	emitService(out, arguments, unhandled)
	emitTimes(out, arguments, now, unhandled)
	emitThreading(out, arguments, unhandled)
	if haErr != nil {
		recorder.Fail(cmdStatusGet, unreadable(cmdStatusGet, haErr))
	}
	return relationships, haErr == nil
}
