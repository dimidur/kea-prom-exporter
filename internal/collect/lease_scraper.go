package collect

// Exporting Kea's leases: reading the pages of its lease table that are due,
// and sending the cached leases.
//
// One reason to change: how a scrape reads and exports Kea's leases.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// LeaseCommandsHook is the Kea hook library that provides lease4-get-page,
// which the lease export needs.
const LeaseCommandsHook = "libdhcp_lease_cmds.so"

// errNoLeaseCommandsHook is why Kea does not support lease4-get-page.
var errNoLeaseCommandsHook = errors.New("the lease export needs Kea to load " + LeaseCommandsHook)

// leaseScraper scrapes lease4-get-page, a page at a time, into a cache it
// exports. Make one with newLeaseScraper; the zero value is not usable.
type leaseScraper struct {
	table  *leaseTable
	reader *leaseReader
	// now reads the time pages are paced by and reads of the table end at.
	now func() time.Time
}

// newLeaseScraper returns the lease scraper that reads Kea's lease table as
// options say, with nothing cached yet, reading the time from now.
func newLeaseScraper(options LeaseOptions, now func() time.Time) leaseScraper {
	return leaseScraper{
		table:  &leaseTable{},
		reader: newLeaseReader(options.RefreshInterval, options.PageSize),
		now:    now,
	}
}

// Commands is lease4-get-page, the control command this scraper sends.
func (leaseScraper) Commands() []string { return []string{cmdLease4GetPage} }

// Describe sends the lease families.
func (leaseScraper) Describe(out chan<- *prometheus.Desc) {
	out <- leaseExpiry
	out <- leaseTableReadTime
}

// Scrape reads, through recorder, the pages of Kea's lease table that are
// due and fit ctx's deadline, up to the end of one read of the whole table
// at most, unless another scrape is reading them, then sends every cached
// lease and when the last read of the table ended. A page that fails ends
// the reading until the next scrape; while leases read earlier are cached,
// they stand in for it, and the failure is stale. A page Kea does not
// support fails with errNoLeaseCommandsHook added.
func (s leaseScraper) Scrape(ctx context.Context, recorder *outcomeRecorder, out chan<- prometheus.Metric, _ *slog.Logger) {
	s.scrapeSelecting(ctx, recorder, out, everyLease())
}

// scrapeSelecting reads the pages that are due as Scrape does, then sends
// the cached leases selection selects and when the last read of the table
// ended. It reads the same pages whichever leases selection selects.
func (s leaseScraper) scrapeSelecting(ctx context.Context, recorder *outcomeRecorder, out chan<- prometheus.Metric, selection leaseSelection) {
	if s.reader.tryHold() {
		s.read(ctx, recorder)
		s.reader.release()
	}
	s.table.emit(out, selection)
}

// read reads the pages Scrape describes into the cache, the reader being
// held.
func (s leaseScraper) read(ctx context.Context, recorder *outcomeRecorder) {
	var lastPageTook time.Duration
	for pageFits(ctx, lastPageTook) {
		request, ok := s.reader.next(s.now())
		if !ok {
			return
		}
		started := time.Now()
		page, err := call(ctx, recorder, cmdLease4GetPage, request.arguments(), request.decode)
		lastPageTook = time.Since(started)
		if err != nil {
			s.fail(recorder, err)
			return
		}
		readAt := s.now()
		s.table.merge(page, readAt)
		s.reader.advance(page, readAt)
		if page.last {
			return
		}
	}
}

// fail reports the page that failed with err as Scrape describes.
func (s leaseScraper) fail(recorder *outcomeRecorder, err error) {
	if errors.Is(err, errors.ErrUnsupported) {
		err = fmt.Errorf("%w: %w", err, errNoLeaseCommandsHook)
		recorder.Fail(cmdLease4GetPage, err)
	}
	if _, cached := s.table.load(); cached {
		recorder.Stale(cmdLease4GetPage, err)
	}
}

// pageFits reports whether a page can start and end before ctx's deadline,
// judged by twice how long the last page took, lastPageTook, zero before a
// first page, which then starts while the deadline has not passed. The time
// left is read on the deadline's own clock, the wall clock, as
// roundDeadline reads it; with no deadline every page fits.
func pageFits(ctx context.Context, lastPageTook time.Duration) bool {
	deadline, ok := ctx.Deadline()
	return !ok || time.Until(deadline) >= 2*lastPageTook
}
