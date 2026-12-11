package collect

// When the daemon started and last committed its configuration, from
// status-get's uptime and reload fields.
//
// One reason to change: how Kea reports its times, or what the exporter makes
// of them.

import (
	"encoding/json"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// The fields the daemon's times are read from: the seconds since it started,
// and since it last committed a configuration.
const (
	uptimeField = "uptime"
	reloadField = "reload"
)

// emitTimes sends when the daemon started and last committed a configuration,
// as Unix timestamps: the whole second of now less the seconds Kea reports
// since each, which Kea counts in whole seconds too
// (docs/explanation/metrics.md, "Times are timestamps"). A time Kea leaves
// out, because it does not know it yet, sends nothing.
func emitTimes(out chan<- prometheus.Metric, arguments map[string]json.RawMessage, now time.Time, unhandled noter) {
	scrapeSecond := float64(now.Unix())
	before := func(seconds float64) float64 { return scrapeSecond - seconds }
	for _, reported := range []numberField{
		{uptimeField, startTime, before},
		{reloadField, configLoadTime, before},
	} {
		emitNumber(out, arguments, reported, unhandled)
	}
}
