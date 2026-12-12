package collect

// What the replies hold that the exporter cannot read: the keys seen, each
// once, and the gauge that counts them, so drift in the replies is alertable
// without restarting at a higher log level.
//
// One reason to change: how the exporter counts what it cannot read
// (docs/explanation/metrics.md, "Statistics the exporter cannot export" and
// "Status fields the exporter cannot read").

import (
	"sync"
	"sync/atomic"

	"github.com/prometheus/client_golang/prometheus"
)

// unhandledKeys is one kind of key the replies hold that the exporter cannot
// read: the keys seen, and the gauge that counts them.
type unhandledKeys struct {
	gauge *prometheus.Desc

	// Collect may run concurrently, so the keys seen are locked, and their
	// number is kept beside them so that emitting it takes no lock.
	mu    sync.Mutex
	seen  map[string]struct{}
	count atomic.Int64
}

// newUnhandledKeys returns unhandledKeys with no key seen, counting them in
// gauge.
func newUnhandledKeys(gauge *prometheus.Desc) *unhandledKeys {
	return &unhandledKeys{gauge: gauge, seen: map[string]struct{}{}}
}

// Add adds key to the keys seen and reports whether it was not already
// among them.
func (k *unhandledKeys) Add(key string) (first bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, seen := k.seen[key]; seen {
		return false
	}
	k.seen[key] = struct{}{}
	k.count.Add(1)
	return true
}

// Describe sends the gauge the keys are counted in.
func (k *unhandledKeys) Describe(out chan<- *prometheus.Desc) { out <- k.gauge }

// Emit sends how many distinct keys have been added since the exporter
// started.
func (k *unhandledKeys) Emit(out chan<- prometheus.Metric) {
	out <- prometheus.MustNewConstMetric(k.gauge, prometheus.GaugeValue, float64(k.count.Load()))
}
