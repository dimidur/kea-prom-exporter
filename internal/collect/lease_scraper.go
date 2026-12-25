package collect

// Exporting Kea's leases: holding the cursor of reads of its lease table,
// handing a round the read of the pages that are due, and sending the cached
// leases.
//
// One reason to change: what a scrape of Kea's leases holds, starts and
// exports.

import (
	"context"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// LeaseCommandsHook is the Kea hook library that provides lease4-get-page,
// which the lease export needs.
const LeaseCommandsHook = "libdhcp_lease_cmds.so"

// leaseScraper scrapes lease4-get-page, a page at a time, into a cache it
// exports the leases of its export from. Make one with newLeaseScraper; the
// zero value is not usable.
type leaseScraper struct {
	export LeaseExport
	table  *leaseTable
	cursor *leasePageCursor
	// now reads the time pages are paced by and reads of the table end at.
	now func() time.Time
}

// newLeaseScraper returns the lease scraper that reads Kea's lease table and
// exports its leases as options say, with nothing cached yet, reading the
// time from now.
func newLeaseScraper(options LeaseOptions, now func() time.Time) leaseScraper {
	return leaseScraper{
		export: options.Export,
		table:  &leaseTable{},
		cursor: newLeasePageCursor(options.RefreshInterval, options.PageSize),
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

// Scrape returns the round's read of the pages of Kea's lease table,
// through recorder, holding the cursor, as leasePageRead describes; its
// finish sends the cached leases. When another round holds the cursor it
// sends the cached leases at once, as emitCached does, and returns nil. It
// reads the same pages whichever leases are exported.
func (s leaseScraper) Scrape(_ context.Context, recorder *outcomeRecorder, readings *roundReadings, out chan<- prometheus.Metric, _ *slog.Logger) pagedRead {
	if !s.cursor.tryHold() {
		s.emitCached(out, readings)
		return nil
	}
	return leasePageRead{scraper: s, recorder: recorder, readings: readings}
}

// emitCached sends the cached leases the export exports by readings, as
// exportSelection decides, and when the last read of the table ended.
func (s leaseScraper) emitCached(out chan<- prometheus.Metric, readings *roundReadings) {
	s.table.emit(out, exportSelection(s.export, readings))
}
