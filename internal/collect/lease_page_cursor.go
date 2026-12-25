package collect

// When the next page of Kea's lease table is read, and from where: the pace
// that spreads one read of the whole table across the refresh interval.
//
// One reason to change: how reading Kea's lease table is paced and resumed.

import (
	"net/netip"
	"time"

	"golang.org/x/time/rate"
)

// leasePageCursor is where and when the reads of Kea's whole lease table
// stand: the page the next request asks for, whether it is due, and who may
// ask. It sends no command itself. The first read is not paced; each later
// one is spread over the refresh interval at the rate of pages the read
// before needed, with at most one read's pages due at once. One holder of
// its slot at a time may use it. Make one with newLeasePageCursor; the zero
// value is not usable.
type leasePageCursor struct {
	slot

	interval time.Duration
	limit    uint32

	// The fields below are touched only by the slot's holder.

	pace *rate.Limiter
	// after is the address the next page starts after; not valid at the
	// start of a read.
	after netip.Addr
	// readPages counts the pages of the current read.
	readPages int
}

// newLeasePageCursor returns the leasePageCursor of reads of the whole table
// every interval, asking for limit leases a page, limit being at least 1,
// with nothing read yet.
func newLeasePageCursor(interval time.Duration, limit uint32) *leasePageCursor {
	return &leasePageCursor{
		slot:     newSlot(),
		interval: interval,
		limit:    limit,
		pace:     rate.NewLimiter(rate.Inf, 1),
	}
}

// next returns the request for the next page, and true, when a page is due
// at now, and takes that page's turn; otherwise false, taking nothing. A
// page that then fails is asked for again.
func (c *leasePageCursor) next(now time.Time) (leasePageRequest, bool) {
	if !c.pace.AllowN(now, 1) {
		return leasePageRequest{}, false
	}
	return leasePageRequest{after: c.after, limit: c.limit}, true
}

// advance moves the cursor on past page, read by now: to the page after it,
// or to the next read of the table after the last. It reports whether
// another page of the same read follows.
func (c *leasePageCursor) advance(page leasePage, now time.Time) bool {
	c.readPages++
	if !page.last {
		c.after = page.cursor
		return true
	}
	c.after = netip.Addr{}
	// The next read needs as many pages as this one, spread over the
	// interval from when this read ends.
	c.pace = limiterEmptiedAt(rate.Every(c.interval/time.Duration(c.readPages)), c.readPages, now)
	c.readPages = 0
	return false
}
