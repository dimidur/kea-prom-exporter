package status

// Sending a field of Kea's reply that holds one number as a gauge.
//
// One reason to change: how a one-number field becomes a gauge.

import (
	"encoding/json"

	"github.com/dimidur/kea-prom-exporter/internal/field"
	"github.com/dimidur/kea-prom-exporter/internal/scrape"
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

// emitNumber sends the number in source's field of arguments as source's
// family. A number Kea leaves out sends nothing.
func emitNumber(out chan<- prometheus.Metric, arguments map[string]json.RawMessage, source numberField, unhandled *scrape.UnhandledKeys) {
	if number, ok := field.Read[float64](arguments[source.name], source.name, unhandled); ok {
		out <- prometheus.MustNewConstMetric(source.family, prometheus.GaugeValue, source.value(number))
	}
}
