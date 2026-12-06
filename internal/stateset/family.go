// Package stateset exports a state that changes at runtime as an OpenMetrics
// StateSet: one series per known state, all present on every scrape, 1 for
// the current state and 0 for the rest (docs/explanation/metrics.md,
// "Changing states are StateSets").
package stateset

// A StateSet family and the series it sends for a current state.
//
// One reason to change: how a changing state is exported.

import (
	"slices"

	"github.com/prometheus/client_golang/prometheus"
)

// Noter notes a state the exporter does not know, under the field it came in.
type Noter interface{ Note(key string) }

// Family is one StateSet metric family: its descriptor, the states it knows,
// and the field of Kea's reply its state is read from.
type Family struct {
	desc   *prometheus.Desc
	states []string
	field  string
}

// NewFamily returns the StateSet family called name, with help, for the
// state read from field. Its one label is "state".
func NewFamily(name, help, field string, states []string) Family {
	return Family{
		desc:   prometheus.NewDesc(name, help, []string{"state"}, nil),
		states: slices.Clone(states),
		field:  field,
	}
}

// Desc is the family's descriptor.
func (f Family) Desc() *prometheus.Desc { return f.desc }

// Emit sends one series per known state, 1 for current and 0 for the rest. A
// current state the family does not know is one more series at 1, and is
// noted to unhandled as field=current. An empty current state, Kea's word for
// one it cannot name, sends nothing.
func (f Family) Emit(out chan<- prometheus.Metric, current string, unhandled Noter) {
	if current == "" {
		return
	}
	if !slices.Contains(f.states, current) {
		unhandled.Note(f.field + "=" + current)
		f.send(out, current, 1)
	}
	for _, state := range f.states {
		f.send(out, state, boolToFloat64(state == current))
	}
}

// send sends the series for state at value.
func (f Family) send(out chan<- prometheus.Metric, state string, value float64) {
	out <- prometheus.MustNewConstMetric(f.desc, prometheus.GaugeValue, value, state)
}

// boolToFloat64 is 1 when value holds and 0 when it does not.
func boolToFloat64(value bool) float64 {
	if value {
		return 1
	}
	return 0
}
