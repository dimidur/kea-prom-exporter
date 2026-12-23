package collect

// The leases the export caches between reads of Kea's lease table, how a
// page read from Kea replaces part of them, and how they are emitted.
//
// One reason to change: how the cached leases are kept, merged or emitted.

import (
	"net/netip"
	"slices"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// replaceRange returns leases, in ascending address order, with the range
// page covers replaced by page's leases. The range starts after page's after,
// or at the first address when after is not valid, and ends at page's cursor,
// or runs to the end on the last page. page's leases must ascend within that
// range, as a decoded page's do. leases is left as it was.
func replaceRange(leases []cachedLease, page leasePage) []cachedLease {
	from := 0
	if page.after.IsValid() {
		from = firstAfter(leases, page.after)
	}
	to := len(leases)
	if !page.last {
		to = firstAfter(leases, page.cursor)
	}
	replaced := make([]cachedLease, 0, from+len(page.leases)+len(leases)-to)
	replaced = append(replaced, leases[:from]...)
	replaced = append(replaced, page.leases...)
	return append(replaced, leases[to:]...)
}

// firstAfter returns the index of the first of leases, in ascending address
// order, whose address is after address, or len(leases) when none is.
func firstAfter(leases []cachedLease, address netip.Addr) int {
	index, found := slices.BinarySearchFunc(leases, address, func(lease cachedLease, address netip.Addr) int {
		return lease.address.Compare(address)
	})
	if found {
		index++
	}
	return index
}

// leaseSnapshot is the cache as one merge left it: the cached leases, in
// ascending address order, and whether a read of Kea's whole lease table has
// ended, and when the last did.
type leaseSnapshot struct {
	leases    []cachedLease
	readEnded bool
	readAt    time.Time
}

// leaseTable caches leases read from Kea. Any number of goroutines may load
// or emit it while one merges pages into it.
type leaseTable struct {
	// snapshot is nil until the first merge.
	snapshot atomic.Pointer[leaseSnapshot]
}

// merge replaces the cached leases page covers, as replaceRange does, and on
// the last page of a read of the whole table records now as when the read
// ended. Only one merge may run at a time.
func (t *leaseTable) merge(page leasePage, now time.Time) {
	merged, _ := t.load()
	merged.leases = replaceRange(merged.leases, page)
	if page.last {
		merged.readEnded, merged.readAt = true, now
	}
	t.snapshot.Store(&merged)
}

// load returns the cache as the last merge left it, and false before the
// first merge.
func (t *leaseTable) load() (leaseSnapshot, bool) {
	if snapshot := t.snapshot.Load(); snapshot != nil {
		return *snapshot, true
	}
	return leaseSnapshot{}, false
}

// emit sends the series of each cached lease selection selects, then when
// the last read of Kea's whole lease table ended, once one has.
func (t *leaseTable) emit(out chan<- prometheus.Metric, selection leaseSelection) {
	snapshot, _ := t.load()
	for _, lease := range snapshot.leases {
		if selection.selects(lease) {
			out <- lease.metric
		}
	}
	if snapshot.readEnded {
		out <- prometheus.MustNewConstMetric(leaseTableReadTime, prometheus.GaugeValue,
			float64(snapshot.readAt.UnixNano())/float64(time.Second))
	}
}
