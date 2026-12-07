package ha

import (
	"encoding/json"

	"github.com/prometheus/client_golang/prometheus"
)

// The HA package's metrics as a prometheus.Collector.

// keyRecorder is a noter that records each key noted, in order.
type keyRecorder []string

// Note records key.
func (r *keyRecorder) Note(key string) { *r = append(*r, key) }

// collector is a prometheus.Collector of the HA package's metrics: it
// describes the HA families and, on every collection, emits what the
// status-get arguments it holds report. Err is what the last Emit returned,
// and Notes what every Emit noted.
type collector struct {
	arguments json.RawMessage
	Err       error
	Notes     keyRecorder
}

// collectorOf returns a collector of arguments, the arguments of a
// status-get reply as a JSON object.
func collectorOf(arguments json.RawMessage) *collector { return &collector{arguments: arguments} }

// Describe sends the HA families.
func (c *collector) Describe(out chan<- *prometheus.Desc) { Describe(out) }

// Collect emits what the arguments report, and keeps Emit's error.
func (c *collector) Collect(out chan<- prometheus.Metric) {
	var fields map[string]json.RawMessage
	if c.Err = json.Unmarshal(c.arguments, &fields); c.Err != nil {
		return
	}
	c.Err = Emit(out, fields, &c.Notes)
}
