package collect

// A read of Kea that sends one call at a time and can stop after any of
// them.
//
// One reason to change: what a round needs of a read it can stop between
// calls.

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
)

// pagedRead is a read of Kea that sends one call at a time and can stop
// after any of them, going on from there in a later round. The scraper it
// reads for holds the read's slot until release.
type pagedRead interface {
	// readNext sends the read's next call under ctx, when one is due, and
	// reports whether another may follow it. A call that fails ends the
	// read in its round; the read has reported the failure.
	readNext(ctx context.Context) bool
	// finish ends the read's part in its round, wherever it stopped, and
	// sends the metrics of the scraper it reads for.
	finish(out chan<- prometheus.Metric)
	// release gives up the read's slot, so a later round may read.
	release()
}
