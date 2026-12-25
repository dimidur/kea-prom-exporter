package collect

// One round's refresh of subnet identity: the calls its read has left, sent
// one at a time, and what the refresh stores and sends once the round is
// done with it.
//
// One reason to change: how a round's refresh of subnet identity goes on
// and ends.

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
)

// subnetRefreshRead is one round's refresh of subnet identity for its
// scraper, whose refresher it holds: where the refresh's read stands, the
// error that stopped it, and the recorder its calls are sent through. A
// pending read with calls of its way has them left to send, each as one
// call of the round's read.
type subnetRefreshRead struct {
	scraper  subnetScraper
	recorder *outcomeRecorder
	read     subnetRead
	err      error
}

// callsLeft reports whether the refresh has a call of its read left to send;
// a read that failed has none.
func (r *subnetRefreshRead) callsLeft() bool { return r.read.calls != nil }

// readNext sends the next call of the refresh's read under ctx and reports
// whether another follows; a call that fails stops the read there, with
// its error. The refresh must have a call left.
func (r *subnetRefreshRead) readNext(ctx context.Context) bool {
	r.read, r.err = r.read.calls.sendNext(ctx, r.recorder)
	return r.callsLeft()
}

// finish settles the refresh with the refresher, as its settle does, then
// sends the cached identity: a command that failed while identity is cached
// is reported stale, as reportStale does.
func (r *subnetRefreshRead) finish(out chan<- prometheus.Metric) {
	err := r.scraper.refresher.settle(r.read, r.err)
	if _, cached := r.scraper.cache.load(); err != nil && cached {
		r.reportStale()
	}
	r.scraper.cache.emit(out)
}

// reportStale reports each of the scraper's commands that failed in the
// round as one whose metrics read last were sent in its place.
func (r *subnetRefreshRead) reportStale() {
	for _, command := range r.scraper.commands {
		if outcome := r.recorder.outcome(command); outcome.kind == failed {
			r.recorder.Stale(command, outcome.err)
		}
	}
}

// release gives up the scraper's refresher.
func (r *subnetRefreshRead) release() { r.scraper.refresher.release() }
