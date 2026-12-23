package collect

// Exporting the leases this Kea serves: status-get, whose HA list says which
// leases those are, then the lease pages, in one scrape.
//
// One reason to change: how a scrape exports the leases this server serves,
// the order its two parts run in and how the HA list reaches the leases.

import (
	"context"
	"log/slog"
	"slices"

	"github.com/prometheus/client_golang/prometheus"
)

// servedLeaseScraper scrapes status-get as statusScraper does, then Kea's
// lease table as leaseScraper does, sending the cached leases that the HA
// list of that status-get says this server serves, and none when the
// status-get failed or its HA list could not be read. What one scrape reads
// decides that scrape's leases only. It sends every status-get metric, so a
// round that has it has no status scraper of its own. Make one with
// newServedLeaseScraper; the zero value is not usable.
type servedLeaseScraper struct {
	status statusScraper
	leases leaseScraper
}

// newServedLeaseScraper returns the scraper that runs status, then leases,
// as servedLeaseScraper describes.
func newServedLeaseScraper(status statusScraper, leases leaseScraper) servedLeaseScraper {
	return servedLeaseScraper{status: status, leases: leases}
}

// Commands are status-get, then lease4-get-page, in the order they are
// sent.
func (s servedLeaseScraper) Commands() []string {
	return slices.Concat(s.status.Commands(), s.leases.Commands())
}

// Describe sends the families of status-get, then the lease families.
func (s servedLeaseScraper) Describe(out chan<- *prometheus.Desc) {
	s.status.Describe(out)
	s.leases.Describe(out)
}

// Scrape sends status-get through recorder and the metrics its reply
// yields, logging to log, then reads the lease pages that are due and sends
// the cached leases the reply's HA list says this server serves, as
// servedLeaseScraper describes.
func (s servedLeaseScraper) Scrape(ctx context.Context, recorder *outcomeRecorder, out chan<- prometheus.Metric, log *slog.Logger) {
	relationships, read := s.status.scrapeReturningHAList(ctx, recorder, out, log)
	var selection leaseSelection
	if read {
		selection = servedByRelationships(relationships)
	}
	s.leases.scrapeSelecting(ctx, recorder, out, selection)
}
