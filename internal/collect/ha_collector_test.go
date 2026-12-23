package collect

import (
	"encoding/json"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/prometheus/client_golang/prometheus"
)

// The HA metrics as a prometheus.Collector.

// haCollector is a prometheus.Collector of the HA metrics: it describes the
// HA families and, on every collection, emits what the status-get arguments
// it holds report. err is the error of the last collection, from decoding the
// arguments or from emitHA, and notes what every emitHA noted.
type haCollector struct {
	arguments json.RawMessage
	err       error
	notes     collecttest.KeyRecorder
}

// haCollectorOf returns an haCollector of arguments, the arguments of a
// status-get reply as a JSON object.
func haCollectorOf(arguments json.RawMessage) *haCollector {
	return &haCollector{arguments: arguments}
}

// Describe sends the HA families.
func (c *haCollector) Describe(out chan<- *prometheus.Desc) { describeHA(out) }

// Collect emits what the arguments report, and keeps emitHA's error.
func (c *haCollector) Collect(out chan<- prometheus.Metric) {
	var fields map[string]json.RawMessage
	if c.err = json.Unmarshal(c.arguments, &fields); c.err != nil {
		return
	}
	_, c.err = emitHA(out, fields, &c.notes)
}
