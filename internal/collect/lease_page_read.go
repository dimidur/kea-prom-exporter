package collect

// One round's read of the pages of Kea's lease table that are due, and how a
// page that fails is reported.
//
// One reason to change: how a round reads a page of Kea's lease table.

import (
	"context"
	"errors"
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
)

// errNoLeaseCommandsHook is why Kea does not support lease4-get-page.
var errNoLeaseCommandsHook = errors.New("the lease export needs Kea to load " + LeaseCommandsHook)

// leasePageRead is one round's read of the pages of Kea's lease table that
// are due, up to the end of one read of the whole table at most, for its
// scraper, whose cursor it holds: each page is sent through recorder and
// merged into the cache, and the read ends at the first page that fails,
// reported as fail describes. Its finish sends the cached leases the export
// exports by readings.
type leasePageRead struct {
	scraper  leaseScraper
	recorder *outcomeRecorder
	readings *roundReadings
}

// readNext reads the next page under ctx, when one is due, into the cache,
// and reports whether another page of the same read of the table follows.
func (r leasePageRead) readNext(ctx context.Context) bool {
	request, ok := r.scraper.cursor.next(r.scraper.now())
	if !ok {
		return false
	}
	page, err := call(ctx, r.recorder, cmdLease4GetPage, request.arguments(), request.decode)
	if err != nil {
		r.fail(err)
		return false
	}
	readAt := r.scraper.now()
	r.scraper.table.merge(page, readAt)
	return r.scraper.cursor.advance(page, readAt)
}

// fail reports the page that failed with err through the recorder: a page
// Kea does not support fails with errNoLeaseCommandsHook added, and while
// leases read earlier are cached, they stand in for it, and the failure is
// stale.
func (r leasePageRead) fail(err error) {
	if errors.Is(err, errors.ErrUnsupported) {
		err = fmt.Errorf("%w: %w", err, errNoLeaseCommandsHook)
		r.recorder.Fail(cmdLease4GetPage, err)
	}
	if _, cached := r.scraper.table.load(); cached {
		r.recorder.Stale(cmdLease4GetPage, err)
	}
}

// finish sends the cached leases, as the scraper's emitCached does.
func (r leasePageRead) finish(out chan<- prometheus.Metric) {
	r.scraper.emitCached(out, r.readings)
}

// release gives up the scraper's cursor.
func (r leasePageRead) release() { r.scraper.cursor.release() }
