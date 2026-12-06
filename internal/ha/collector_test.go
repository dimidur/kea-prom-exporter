package ha

import (
	"encoding/json"

	"github.com/dimidur/kea-prom-exporter/internal/scrape/scrapetest"
	"github.com/prometheus/client_golang/prometheus"
)

// The HA reading as a prometheus.Collector.

// emitter is the HA reading on its own as a prometheus.Collector: it
// describes the HA families and, on every collection, emits what the
// status-get arguments it holds report. Err is what the last Emit returned,
// and Notes what every Emit noted.
type emitter struct {
	arguments json.RawMessage
	Err       error
	Notes     scrapetest.Notes
}

// emitting is the HA reading of arguments, the arguments of a status-get
// reply as a JSON object.
func emitting(arguments json.RawMessage) *emitter { return &emitter{arguments: arguments} }

// Describe sends the HA families.
func (e *emitter) Describe(out chan<- *prometheus.Desc) { Describe(out) }

// Collect emits what the arguments report, and keeps Emit's error.
func (e *emitter) Collect(out chan<- prometheus.Metric) {
	var fields map[string]json.RawMessage
	if e.Err = json.Unmarshal(e.arguments, &fields); e.Err != nil {
		return
	}
	e.Err = Emit(out, fields, &e.Notes)
}
