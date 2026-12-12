package collect

// Noting what a reply holds that the exporter cannot read: what a key is
// noted to, the counter a scraper keeps such keys in, the noter that adds
// each key to that counter and logs it the first time, and the noter that
// notes a nested key under its path.
//
// One reason to change: the name a key is noted under, and how a noted key
// reaches its counter and the log.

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
	// Debug, not info: the replies of a version newer than the supported one
	// can hold many keys this exporter does not read, and printing all of
	// them on the first scrape buries anything that matters.
	n.log.Debug(n.message, n.attribute, key)
}

// fieldPath is key's dotted path within field: field.key.
func fieldPath(field, key string) string { return field + "." + key }

// pathNoter is a noter that notes each key to unhandled under its path
// within field.
type pathNoter struct {
	field     string
	unhandled noter
}

// Note notes key to the noter under its path within the field.
func (n pathNoter) Note(key string) { n.unhandled.Note(fieldPath(n.field, key)) }
