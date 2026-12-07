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

// noter notes a state the exporter does not know, under its key.
type noter interface{ Note(key string) }

// Family is one StateSet metric family: its descriptor, the states it knows,
// and the name an unknown state is noted under.
type Family struct {
	desc    *prometheus.Desc
	states  []string
	noteKey string
}

// NewFamily returns the StateSet family called name, with help, noting an
// unknown state under noteKey. Its labels are labelNames, then "state".
func NewFamily(name, help, noteKey string, states []string, labelNames ...string) Family {
	return Family{
		desc:    prometheus.NewDesc(name, help, append(slices.Clone(labelNames), "state"), nil),
		states:  slices.Clone(states),
		noteKey: noteKey,
	}
}

// Desc is the family's descriptor.
func (f Family) Desc() *prometheus.Desc { return f.desc }

// Emit sends one series per known state, labelled with labelValues, 1 for
// current and 0 for the rest. A current state the family does not know is
// one more series at 1, and is noted to unhandled as noteKey=current. An
// empty current state sends nothing.
func (f Family) Emit(out chan<- prometheus.Metric, current string, unhandled noter, labelValues ...string) {
	if current == "" {
		return
	}
	if !slices.Contains(f.states, current) {
		unhandled.Note(f.noteKey + "=" + current)
		f.send(out, current, 1, labelValues)
	}
	for _, state := range f.states {
		f.send(out, state, boolToFloat64(state == current), labelValues)
	}
}

// send sends the series for state, labelled with labelValues, at value.
func (f Family) send(out chan<- prometheus.Metric, state string, value float64, labelValues []string) {
	out <- prometheus.MustNewConstMetric(f.desc, prometheus.GaugeValue, value, slices.Concat(labelValues, []string{state})...)
}

// boolToFloat64 is 1 when value holds and 0 when it does not.
func boolToFloat64(value bool) float64 {
	if value {
		return 1
	}
	return 0
}
