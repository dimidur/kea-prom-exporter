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

// leaseReader is where and when the reads of Kea's whole lease table stand:
// the page the next request asks for, whether it is due, and who may ask.
// The first read is not paced; each later one is spread over the refresh
// interval at the rate of pages the read before needed, with at most one
// read's pages due at once. One holder at a time may use it. Make one with
// newLeaseReader; the zero value is not usable.
type leaseReader struct {
	interval time.Duration
	limit    uint32
	// held has room for one: the holder holds the slot.
	held chan struct{}

	// The fields below are touched only by the holder.

	pace *rate.Limiter
	// after is the address the next page starts after; not valid at the
	// start of a read.
	after netip.Addr
	// readPages counts the pages of the current read.
	readPages int
}

// newLeaseReader returns the leaseReader that reads the whole table every
// interval, asking for limit leases a page, limit being at least 1, with
// nothing read yet.
func newLeaseReader(interval time.Duration, limit uint32) *leaseReader {
	return &leaseReader{
		interval: interval,
		limit:    limit,
		held:     make(chan struct{}, 1),
		pace:     rate.NewLimiter(rate.Inf, 1),
	}
}

// tryHold takes the reader for the caller and reports whether it could:
// false while another holds it.
func (r *leaseReader) tryHold() bool {
	select {
	case r.held <- struct{}{}:
		return true
	default:
		return false
	}
}

// release gives the reader back after tryHold.
func (r *leaseReader) release() { <-r.held }

// next returns the request for the next page, and true, when a page is due
// at now, and takes that page's turn; otherwise false, taking nothing. A
// page that then fails is asked for again.
func (r *leaseReader) next(now time.Time) (leasePageRequest, bool) {
	if !r.pace.AllowN(now, 1) {
		return leasePageRequest{}, false
	}
	return leasePageRequest{after: r.after, limit: r.limit}, true
}

// advance moves the reader on past page, read by now: to the page after it,
// or to the next read of the table after the last.
func (r *leaseReader) advance(page leasePage, now time.Time) {
	r.readPages++
	if !page.last {
		r.after = page.cursor
		return
	}
	r.after = netip.Addr{}
	// The next read needs as many pages as this one, spread over the
	// interval. A new limiter starts full, which would make the next read's
	// pages due at once, so it is emptied as this read ends.
	r.pace = rate.NewLimiter(rate.Every(r.interval/time.Duration(r.readPages)), r.readPages)
	r.pace.AllowN(now, r.readPages)
	r.readPages = 0
}
