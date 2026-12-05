package ha

import (
	"encoding/json"

	"github.com/prometheus/client_golang/prometheus"
)

// The HA reading as a collector, so its tests read it the way a registry
// does.

// emitter is the HA reading on its own as a prometheus.Collector, so it is
// read the way a registry reads it: it describes the HA families and, on
// every collection, emits what the status-get arguments it holds report. Err
// is what the last Emit returned.
type emitter struct {
	arguments json.RawMessage
	Err       error
}

// emitting is the HA reading of arguments, the arguments of a status-get
// reply, which the tests give as a JSON object.
func emitting(arguments json.RawMessage) *emitter { return &emitter{arguments: arguments} }

// Describe sends the HA families.
func (e *emitter) Describe(out chan<- *prometheus.Desc) { Describe(out) }

// Collect emits what the arguments report, and keeps Emit's error.
func (e *emitter) Collect(out chan<- prometheus.Metric) {
	var fields map[string]json.RawMessage
	if e.Err = json.Unmarshal(e.arguments, &fields); e.Err != nil {
		return
	}
	e.Err = Emit(out, fields)
}
