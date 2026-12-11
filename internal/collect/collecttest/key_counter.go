package collecttest

// A counter of unhandled keys that records what it is given.
//
// One reason to change: what a test can read back of the keys a scraper
// noted.

import (
	"slices"

	"github.com/prometheus/client_golang/prometheus"
)

// KeyCounter is a counter of the keys a scraper cannot read that records
// each key added, in order, repeats included, and how many times it was
// emitted. It describes and emits nothing. Its zero value is ready to use.
// It is not safe for concurrent use.
type KeyCounter struct {
	Keys  []string
	Emits int
}

// Add records key and reports whether it was not added before.
func (c *KeyCounter) Add(key string) (first bool) {
	first = !slices.Contains(c.Keys, key)
	c.Keys = append(c.Keys, key)
	return first
}

// Describe sends nothing.
func (*KeyCounter) Describe(chan<- *prometheus.Desc) {}

// Emit records that it was called, and sends nothing.
func (c *KeyCounter) Emit(chan<- prometheus.Metric) { c.Emits++ }
