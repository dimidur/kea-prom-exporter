package collect

// A lease as Kea reports it, and the cached lease the export makes of it.
//
// One reason to change: what the export takes from a lease Kea reports:
// whether it is cached, its series, and the peer it is placed with.

import (
	"math"
	"net/netip"
	"strconv"

	"github.com/prometheus/client_golang/prometheus"
)

// infiniteLifetime is the valid-lft of a lease that never expires.
const infiniteLifetime = math.MaxUint32

// defaultLeaseState is the state of a lease in use: not declined, reclaimed,
// released or registered.
const defaultLeaseState = 0

// keaLease is one lease as lease4-get-page reports it, read for what the
// export takes from it.
type keaLease struct {
	Address  netip.Addr `json:"ip-address"`
	MAC      colonHex   `json:"hw-address"`
	ClientID colonHex   `json:"client-id"`
	Hostname string     `json:"hostname"`
	Subnet   uint32     `json:"subnet-id"`
	CLTT     int64      `json:"cltt"`
	ValidLft uint32     `json:"valid-lft"`
	State    int        `json:"state"`
}

// cachedLease is a lease the export caches: its address, the series it is
// exported as, and the load-balancing peer Kea's HA hook places it with.
type cachedLease struct {
	address netip.Addr
	metric  prometheus.Metric
	// peer is the index in scopeOwningRoles of the peer Kea's HA hook places
	// the lease with when two peers share the leases, or
	// noLoadBalancingPeer.
	peer int
}

// cached returns the cachedLease of the lease, and true, when the lease is in
// the default state; false for any other. Its series is when it expires,
// cltt plus valid-lft or +Inf for a lease that never does, labelled by its
// address, MAC, client identifier, hostname and subnet ID, each identifier
// as Kea writes it.
func (l keaLease) cached() (cachedLease, bool) {
	if l.State != defaultLeaseState {
		return cachedLease{}, false
	}
	expiry := math.Inf(1)
	if l.ValidLft != infiniteLifetime {
		expiry = float64(l.CLTT + int64(l.ValidLft))
	}
	return cachedLease{
		address: l.Address,
		metric: prometheus.MustNewConstMetric(leaseExpiry, prometheus.GaugeValue, expiry,
			l.Address.String(), l.MAC.text, l.ClientID.text, l.Hostname, strconv.FormatUint(uint64(l.Subnet), 10)),
		peer: l.loadBalancingPeer(),
	}, true
}
