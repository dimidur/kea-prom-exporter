package collect

// The subnet identity the export caches between reads, and how it is
// emitted.
//
// One reason to change: how the cached subnet identity is kept or emitted.

import (
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// subnetSnapshot is subnet identity as one read left it: the series of
// each subnet, the hash of the configuration it was read from, empty when
// it was read without one, and when it was read or last found unchanged.
type subnetSnapshot struct {
	info   []prometheus.Metric
	hash   string
	readAt time.Time
}

// newSubnetSnapshot returns the snapshot of subnets, read at readAt from the
// configuration whose hash is hash, each subnet a series of family.
func newSubnetSnapshot(family subnetInfo, subnets []subnetIdentity, hash string, readAt time.Time) subnetSnapshot {
	info := make([]prometheus.Metric, 0, len(subnets))
	for _, subnet := range subnets {
		info = append(info, family.series(subnet))
	}
	return subnetSnapshot{info: info, hash: hash, readAt: readAt}
}

// subnetCache caches subnet identity read from Kea. Any number of
// goroutines may load or emit it while one stores or confirms it.
type subnetCache struct {
	// snapshot is nil until the first store.
	snapshot atomic.Pointer[subnetSnapshot]
}

// store replaces the cached identity with snapshot. Only one store or
// confirm may run at a time.
func (c *subnetCache) store(snapshot subnetSnapshot) {
	c.snapshot.Store(&snapshot)
}

// confirm records now as when the cached identity was last found
// unchanged, and does nothing before the first store. Only one store or
// confirm may run at a time.
func (c *subnetCache) confirm(now time.Time) {
	if confirmed, cached := c.load(); cached {
		confirmed.readAt = now
		c.store(confirmed)
	}
}

// load returns the identity the last store left, as the last confirm left
// it, and false before the first store.
func (c *subnetCache) load() (subnetSnapshot, bool) {
	if snapshot := c.snapshot.Load(); snapshot != nil {
		return *snapshot, true
	}
	return subnetSnapshot{}, false
}

// emit sends the series of each cached subnet, then when its identity was
// last read or found unchanged, once it has been read.
func (c *subnetCache) emit(out chan<- prometheus.Metric) {
	snapshot, cached := c.load()
	if !cached {
		return
	}
	for _, info := range snapshot.info {
		out <- info
	}
	out <- prometheus.MustNewConstMetric(subnetInfoReadTime, prometheus.GaugeValue, unixSeconds(snapshot.readAt))
}
