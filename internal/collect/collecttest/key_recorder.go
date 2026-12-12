package collecttest

// A recorder of the keys a scraper notes as unreadable.
//
// One reason to change: what a test reads back of the keys a scraper noted.

import (
	"slices"

	"github.com/prometheus/client_golang/prometheus"
)

// KeyRecorder stands in for both the noter a scraper notes a key it cannot
// read to and the counter such keys are kept in. It records each key it is
// given, in order, repeats included, and how many times it was emitted; it
// describes and emits nothing. Its zero value is ready to use. It is not
// safe for concurrent use.
type KeyRecorder struct {
	Keys  []string
	Emits int
}

// Note records key.
func (r *KeyRecorder) Note(key string) { r.Add(key) }

// Add records key and reports whether it was not recorded before.
func (r *KeyRecorder) Add(key string) (first bool) {
	first = !slices.Contains(r.Keys, key)
	r.Keys = append(r.Keys, key)
	return first
}

// Describe sends nothing.
func (*KeyRecorder) Describe(chan<- *prometheus.Desc) {}

// Emit records that it was called, and sends nothing.
func (r *KeyRecorder) Emit(chan<- prometheus.Metric) { r.Emits++ }
