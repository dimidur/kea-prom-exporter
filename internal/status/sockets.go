package status

// The state of the daemon's DHCP sockets, from status-get's sockets field.
//
// One reason to change: how Kea reports its sockets, or what the exporter
// makes of it.

import (
	"encoding/json"

	"github.com/dimidur/kea-prom-exporter/internal/field"
	"github.com/prometheus/client_golang/prometheus"
)

// The sockets field, and the keys of it the sockets are read from.
const (
	socketsField     = "sockets"
	socketsStatusKey = "status"
	socketsErrorsKey = "errors"
)

// knownSocketStates are the states Kea reports for the daemon's DHCP
// sockets, all of them together.
var knownSocketStates = []string{"ready", "retrying", "failed"}

// emitSockets sends the sockets' state and error count from the sockets field
// of arguments: one status for all of the daemon's sockets, and the errors
// Kea collects from every interface. Kea lists errors only when the sockets
// are not ready, so a list it leaves out, or sends as null, is 0 errors.
// Absent sockets send nothing. The error count is the number of errors, not
// their text, which is free-form and stays in Kea's log
// (docs/explanation/metrics.md, "Socket and service health").
func emitSockets(out chan<- prometheus.Metric, arguments map[string]json.RawMessage, unhandled noter) {
	sockets, ok := field.Read[map[string]json.RawMessage](arguments[socketsField], socketsField, unhandled)
	if !ok {
		return
	}
	if status, ok := field.Read[string](sockets[socketsStatusKey], path(socketsField, socketsStatusKey), unhandled); ok {
		socketsState.Emit(out, status, unhandled)
	}
	var listed []string
	if errorsField := sockets[socketsErrorsKey]; len(errorsField) > 0 {
		// Unlike field.Read, null decodes here, to no errors.
		if err := json.Unmarshal(errorsField, &listed); err != nil {
			unhandled.Note(path(socketsField, socketsErrorsKey))
			return
		}
	}
	out <- prometheus.MustNewConstMetric(socketsErrors, prometheus.GaugeValue, float64(len(listed)))
}
