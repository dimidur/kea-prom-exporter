package collect

// One lease4-get-page: what it asks Kea for, and what its reply says about
// paging: the cached leases it holds and where the next page starts.
//
// One reason to change: what lease4-get-page takes or answers.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
)

// cmdLease4GetPage is Kea's control command that returns a page of IPv4
// leases, by address.
const cmdLease4GetPage = "lease4-get-page"

// Why a page cannot be read.
var (
	errLeaseWithoutAddress = errors.New("a lease has no IPv4 address")
	errLeasesOutOfOrder    = errors.New("the leases do not ascend from the page's start")
)

// leasePageRequest is one lease4-get-page: the page of up to limit leases
// after the address after, or the first page when after is not valid. limit
// is at least 1.
type leasePageRequest struct {
	after netip.Addr
	limit uint32
}

// leasePageQuery is the arguments lease4-get-page takes.
type leasePageQuery struct {
	From  string `json:"from"`
	Limit uint32 `json:"limit"`
}

// arguments returns the arguments of the lease4-get-page that asks for the
// page.
func (r leasePageRequest) arguments() json.RawMessage {
	from := "start"
	if r.after.IsValid() {
		from = r.after.String()
	}
	// A struct of a string and an integer always encodes.
	arguments, _ := json.Marshal(leasePageQuery{From: from, Limit: r.limit})
	return arguments
}

// leasePage is what one lease4-get-page reply says.
type leasePage struct {
	// after is the address the page was asked for after; not valid for the
	// first page.
	after netip.Addr
	// leases are the page's cached leases, in address order, each after
	// after and up to cursor.
	leases []cachedLease
	// cursor is the page's last address, whether or not its lease is
	// cached: the next page starts after it. Not valid when the page holds
	// no lease.
	cursor netip.Addr
	// last is whether the page held fewer leases than asked for, so no
	// lease follows it.
	last bool
}

// leasePageReply is the arguments of a lease4-get-page reply.
type leasePageReply struct {
	Leases []keaLease `json:"leases"`
}

// decode returns what the arguments of the reply to the request say. It
// refuses a page with a lease without an IPv4 address, or whose addresses do
// not ascend from the request's after, since a page is merged as the range
// they span. It refuses a page with a MAC or client identifier that is not
// colon-separated hex too, with errNotColonHex, since a lease's
// load-balancing peer is hashed from their octets.
func (r leasePageRequest) decode(arguments json.RawMessage) (leasePage, error) {
	var reply leasePageReply
	if err := json.Unmarshal(arguments, &reply); err != nil {
		return leasePage{}, err
	}
	page := leasePage{after: r.after, last: uint64(len(reply.Leases)) < uint64(r.limit)}
	previous := r.after
	for _, lease := range reply.Leases {
		if !lease.Address.Is4() {
			return leasePage{}, errLeaseWithoutAddress
		}
		if previous.IsValid() && lease.Address.Compare(previous) <= 0 {
			return leasePage{}, fmt.Errorf("%w: %s after %s", errLeasesOutOfOrder, lease.Address, previous)
		}
		previous = lease.Address
		if cached, ok := lease.cached(); ok {
			page.leases = append(page.leases, cached)
		}
	}
	if len(reply.Leases) > 0 {
		page.cursor = previous
	}
	return page, nil
}
