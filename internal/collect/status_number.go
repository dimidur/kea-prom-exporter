package collect

// Sending a field of Kea's reply that holds one number as a gauge.
//
// One reason to change: how a one-number field becomes a gauge.

import (
	"encoding/json"

	"github.com/prometheus/client_golang/prometheus"
)

// numberField is a field of status-get that holds one number, the family it
// is exported as, and how the number becomes the gauge's value.
type numberField struct {
	name   string
	family *prometheus.Desc
	value  func(number float64) float64
}

// asReported is the value of a number exported as Kea reports it.
func asReported(number float64) float64 { return number }

// emitNumber sends the number in fields[source.name] as source's family,
// with labelValues as its label values. A number Kea leaves out sends
// nothing, and a value that is not a number is noted to unhandled under
// source.name.
func emitNumber(out chan<- prometheus.Metric, fields map[string]json.RawMessage, source numberField, unhandled noter, labelValues ...string) {
	if number, ok := readField[float64](fields[source.name], source.name, unhandled); ok {
		out <- prometheus.MustNewConstMetric(source.family, prometheus.GaugeValue, source.value(number), labelValues...)
	}
}
