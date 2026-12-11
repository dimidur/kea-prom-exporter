package collect

// A state that changes at runtime, exported as an OpenMetrics StateSet: one
// series per known state, all present on every scrape, 1 for the current
// state and 0 for the rest (docs/explanation/metrics.md, "Changing states
// are StateSets").
//
// One reason to change: how a changing state is exported.

import (
	"slices"

	"github.com/prometheus/client_golang/prometheus"
)

// stateSet is one StateSet metric family: its descriptor, the states it
// knows, and the name an unknown state is noted under.
type stateSet struct {
	desc    *prometheus.Desc
	states  []string
	noteKey string
}

// newStateSet returns the StateSet family called name, with help, noting an
// unknown state under noteKey. Its labels are labelNames, then "state".
func newStateSet(name, help, noteKey string, states []string, labelNames ...string) stateSet {
	return stateSet{
		desc:    prometheus.NewDesc(name, help, append(slices.Clone(labelNames), "state"), nil),
		states:  slices.Clone(states),
		noteKey: noteKey,
	}
}

// descriptor is the family's descriptor.
func (set stateSet) descriptor() *prometheus.Desc { return set.desc }

// emit sends one series per known state, labelled with labelValues, 1 for
// current and 0 for the rest. A current state the family does not know is
// one more series at 1, and is noted to unhandled as noteKey=current. An
// empty current state sends nothing.
func (set stateSet) emit(out chan<- prometheus.Metric, current string, unhandled noter, labelValues ...string) {
	if current == "" {
		return
	}
	if !slices.Contains(set.states, current) {
		unhandled.Note(set.noteKey + "=" + current)
		set.send(out, current, 1, labelValues)
	}
	for _, state := range set.states {
		set.send(out, state, boolToFloat64(state == current), labelValues)
	}
}

// send sends the series for state, labelled with labelValues, at value.
func (set stateSet) send(out chan<- prometheus.Metric, state string, value float64, labelValues []string) {
	out <- prometheus.MustNewConstMetric(set.desc, prometheus.GaugeValue, value, slices.Concat(labelValues, []string{state})...)
}
