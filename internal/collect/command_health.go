package collect

// What the exporter reports of each command's health across rounds.
//
// One reason to change: what a command's health carries from one round to
// the next.

import (
	"sync/atomic"

	"github.com/prometheus/client_golang/prometheus"
)

// commandHealth is a control command, how often it has failed, and how its
// last attempt went. Rounds may run concurrently, so both are atomic.
type commandHealth struct {
	name string

	// Cumulative failures since exporter start.
	failures atomic.Uint64
	// lastUp is whether the command's last attempt succeeded, nil before its
	// first.
	lastUp atomic.Pointer[bool]
}

// report records the command's outcome this round in its health, and sends
// its up gauge and its count of failures. A command that succeeded or failed
// this round is up as it went, and a failure counts as one more unless it
// was cancelled, which says nothing about Kea. A command not sent is up as
// its last attempt went, and has no up gauge before its first; a cancelled
// attempt is not that last attempt.
func (h *commandHealth) report(out chan<- prometheus.Metric, outcome commandOutcome) {
	count := h.failures.Load()
	counted := outcome.kind == failed && !outcome.cancelled()
	if counted {
		count = h.failures.Add(1)
	}
	lastUp := h.lastUp.Load()
	if outcome.kind != notSent {
		wentUp := outcome.kind == succeeded
		if wentUp || counted {
			h.lastUp.Store(&wentUp)
		}
		lastUp = &wentUp
	}
	if lastUp != nil {
		out <- prometheus.MustNewConstMetric(commandUp, prometheus.GaugeValue, boolToFloat64(*lastUp), h.name)
	}
	out <- prometheus.MustNewConstMetric(scrapeErrors, prometheus.CounterValue, float64(count), h.name)
}
