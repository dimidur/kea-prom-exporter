package collect

// What Kea reports that the exporter cannot read: noting each key once,
// logging it, and counting it in a gauge, so drift after a Kea upgrade is
// alertable without restarting at a higher log level.
//
// One reason to change: how the exporter notes and counts what it cannot
// read (docs/explanation/metrics.md, "Statistics the exporter cannot export"
// and "Status fields the exporter cannot read").

import (
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/prometheus/client_golang/prometheus"
)

// unhandledKeys is one kind of key Kea reports that the exporter cannot
// read: the keys seen, each logged once, and the gauge that counts them.
type unhandledKeys struct {
	gauge              *prometheus.Desc
	log                *slog.Logger
	message, attribute string

	// Collect may run concurrently, so the keys seen are locked, and their
	// number is kept beside them so that emitting it takes no lock.
	mu    sync.Mutex
	seen  map[string]struct{}
	count atomic.Int64
}

// newUnhandledKeys returns unhandledKeys with no key seen, counting them in
// gauge and logging each to log the first time it is seen, as message with
// the key under attribute.
func newUnhandledKeys(gauge *prometheus.Desc, log *slog.Logger, message, attribute string) *unhandledKeys {
	return &unhandledKeys{gauge: gauge, log: log, message: message, attribute: attribute, seen: map[string]struct{}{}}
}

// Note records key, logging it the first time it is seen.
func (k *unhandledKeys) Note(key string) {
	if !k.firstSighting(key) {
		return
	}
	// Debug, not info: a Kea newer than the supported one, or a hook of its
	// own, can report many keys this exporter does not read, and printing
	// all of them on the first scrape buries anything that matters.
	k.log.Debug(k.message, k.attribute, key)
}

// firstSighting adds key to the keys seen and reports whether it was not
// already among them.
func (k *unhandledKeys) firstSighting(key string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, seen := k.seen[key]; seen {
		return false
	}
	k.seen[key] = struct{}{}
	k.count.Add(1)
	return true
}

// Emit sends how many distinct keys have been noted since the exporter
// started.
func (k *unhandledKeys) Emit(out chan<- prometheus.Metric) {
	out <- prometheus.MustNewConstMetric(k.gauge, prometheus.GaugeValue, float64(k.count.Load()))
}
