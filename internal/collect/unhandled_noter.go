package collect

// Noting what Kea reports that the exporter cannot read: what a key is noted
// to, the counter a scraper keeps such keys in, and the noter that adds each
// key to that counter and logs it the first time.
//
// One reason to change: how a noted key reaches its counter and the log.

import (
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"
)

// noter notes a key that cannot be read, or a state that is not known, under
// its name.
type noter interface{ Note(key string) }

// unhandledCounter counts the distinct keys of one kind that cannot be read.
type unhandledCounter interface {
	// Add adds key to the keys seen and reports whether it was not already
	// among them.
	Add(key string) (first bool)
	// Describe sends the family the count is exported as.
	Describe(out chan<- *prometheus.Desc)
	// Emit sends the count of the keys seen.
	Emit(out chan<- prometheus.Metric)
}

// loggingNoter is a noter that adds each key to counter and, the first time
// counter sees the key, logs message to log with the key under attribute.
type loggingNoter struct {
	counter            unhandledCounter
	log                *slog.Logger
	message, attribute string
}

// Note adds key to the counter, logging it if the counter had not seen it.
func (n loggingNoter) Note(key string) {
	if !n.counter.Add(key) {
		return
	}
	// Debug, not info: a Kea newer than the supported one, or a hook of its
	// own, can report many keys this exporter does not read, and printing
	// all of them on the first scrape buries anything that matters.
	n.log.Debug(n.message, n.attribute, key)
}
