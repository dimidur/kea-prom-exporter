package collect

// One kind of key a reply holds that the exporter cannot read: the gauge its
// keys are counted in, and how each is logged the first time.
//
// One reason to change: what makes up a kind of key that cannot be read.

import (
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"
)

// unhandledKind is one kind of key that cannot be read: the gauge its
// distinct keys are counted in, and the message each is logged with the
// first time, the key under attribute.
type unhandledKind struct {
	gauge              *prometheus.Desc
	message, attribute string
}

// newCounter returns a counter of the kind's keys, in its gauge, none seen
// yet.
func (k unhandledKind) newCounter() *unhandledKeys { return newUnhandledKeys(k.gauge) }

// newNoter returns the noter that adds each key to counter and, the first
// time counter sees the key, logs it to log with the kind's message and
// attribute.
func (k unhandledKind) newNoter(counter unhandledCounter, log *slog.Logger) loggingNoter {
	return loggingNoter{counter: counter, log: log, message: k.message, attribute: k.attribute}
}
