package collect

// What Kea reports that the exporter cannot read: noting each key once,
// logging it, and counting it in a gauge, so drift after a Kea upgrade is
// alertable without restarting at a higher log level.
//
// One reason to change: how the exporter notes and counts what it cannot
// read (docs/explanation/metrics.md, "Statistics the exporter cannot
// export").

import (
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/prometheus/client_golang/prometheus"
)

// UnhandledKeys is one kind of key Kea reports that the exporter cannot read:
// the keys seen, each logged once, and the gauge that counts them.
type UnhandledKeys struct {
	gauge              *prometheus.Desc
	log                *slog.Logger
	message, attribute string

	// Collect may run concurrently, so the keys seen are locked, and their
	// number is kept beside them so that emitting it takes no lock.
	mu    sync.Mutex
	seen  map[string]struct{}
	count atomic.Int64
}

// NewUnhandledKeys returns UnhandledKeys with no key seen, counting them in
// gauge and logging each to log the first time it is seen, as message with
// the key under attribute.
func NewUnhandledKeys(gauge *prometheus.Desc, log *slog.Logger, message, attribute string) *UnhandledKeys {
	return &UnhandledKeys{gauge: gauge, log: log, message: message, attribute: attribute, seen: map[string]struct{}{}}
}

// Note records key, logging it the first time it is seen.
func (u *UnhandledKeys) Note(key string) {
	if !u.firstSighting(key) {
		return
	}
	// Debug, not info: a Kea newer than the supported one, or a hook of its
	// own, can report many keys this exporter does not read, and printing
	// all of them on the first scrape buries anything that matters.
	u.log.Debug(u.message, u.attribute, key)
}

// firstSighting adds key to the keys seen and reports whether it was not
// already among them.
func (u *UnhandledKeys) firstSighting(key string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if _, seen := u.seen[key]; seen {
		return false
	}
	u.seen[key] = struct{}{}
	u.count.Add(1)
	return true
}

// Emit sends how many distinct keys have been noted since the exporter
// started.
func (u *UnhandledKeys) Emit(out chan<- prometheus.Metric) {
	out <- prometheus.MustNewConstMetric(u.gauge, prometheus.GaugeValue, float64(u.count.Load()))
}
