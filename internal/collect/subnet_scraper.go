package collect

// Exporting Kea's subnet identity: refreshing the cached identity when a
// refresh is due, and sending it.
//
// One reason to change: how a scrape refreshes and exports subnet identity.

import (
	"context"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// subnetScraper scrapes Kea's subnet identity into a cache it exports,
// refreshing it as subnetRefresher does. A round that finds another holding
// the refresher sends the cache as it stands. A command that fails while
// identity is cached reports the cache as sent in its place; with nothing
// cached it leaves the round without the metrics it would have yielded.
// Make one with newSubnetScraper; the zero value is not usable.
type subnetScraper struct {
	cache     *subnetCache
	refresher *subnetRefresher
	family    subnetInfo
	commands  []string
}

// newSubnetScraper returns the subnetScraper that exports subnet identity
// as options say, with the user-context keys options name as labels,
// reading the time from now. It logs to log, as a warning, each key whose
// label is not named context_ followed by the key, with that label.
func newSubnetScraper(options SubnetOptions, now func() time.Time, log *slog.Logger) subnetScraper {
	labels, renames := newContextLabels(options.ContextKeys)
	for _, rename := range renames {
		log.Warn("user-context key exported as a label of another name", "key", rename.key, "label", rename.label)
	}
	family := newSubnetInfo(labels)
	cache := &subnetCache{}
	source := newSubnetSourceReader(len(labels) > 0)
	return subnetScraper{
		cache:     cache,
		refresher: newSubnetRefresher(cache, family, source, options.RefreshInterval, now),
		family:    family,
		commands:  source.commands(),
	}
}

// Commands are the commands a refresh may send, subnet4-get only when
// user-context is exported.
func (s subnetScraper) Commands() []string { return s.commands }

// Describe sends the subnet identity families.
func (s subnetScraper) Describe(out chan<- *prometheus.Desc) {
	out <- s.family.desc
	out <- subnetInfoReadTime
}

// Scrape refreshes the cached identity through recorder when the refresher
// is free and a refresh due, logging to log, then sends the cached
// identity, as subnetScraper describes. It has no read to stop between
// calls.
func (s subnetScraper) Scrape(ctx context.Context, recorder *outcomeRecorder, _ *roundReadings, out chan<- prometheus.Metric, log *slog.Logger) pagedRead {
	if s.refresher.tryHold() {
		err := s.refreshThenRelease(ctx, recorder, log)
		if _, cached := s.cache.load(); err != nil && cached {
			s.reportStale(recorder)
		}
	}
	s.cache.emit(out)
	return nil
}

// refreshThenRelease refreshes the cached identity as subnetRefresher does,
// the refresher being held, and releases it however the refresh ends, a
// panic included, so a later round may refresh.
func (s subnetScraper) refreshThenRelease(ctx context.Context, recorder *outcomeRecorder, log *slog.Logger) error {
	defer s.refresher.release()
	return s.refresher.refresh(ctx, recorder, log)
}

// reportStale reports each command that failed in the round as one whose
// metrics read last were sent in its place.
func (s subnetScraper) reportStale(recorder *outcomeRecorder) {
	for _, command := range s.commands {
		if outcome := recorder.outcome(command); outcome.kind == failed {
			recorder.Stale(command, outcome.err)
		}
	}
}
