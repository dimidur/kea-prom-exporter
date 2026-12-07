package status

// Whether the DHCP service is enabled, and what holds it disabled, from
// status-get's dhcp-state field.
//
// One reason to change: how Kea reports the service's state, or what the
// exporter makes of it.

import (
	"encoding/json"

	"github.com/dimidur/kea-prom-exporter/internal/field"
	"github.com/prometheus/client_golang/prometheus"
)

// The dhcp-state field, and the keys of it the service's state is read from.
const (
	serviceField        = "dhcp-state"
	globallyDisabledKey = "globally-disabled"
	disabledByUserKey   = "disabled-by-user"
	disabledByLocalKey  = "disabled-by-local-command"
	disabledByRemoteKey = "disabled-by-remote-command"
	disabledByDBKey     = "disabled-by-db-connection"
)

// disableReason is one reason Kea can hold the service disabled for: the
// label it is exported under, the dhcp-state key it is read from, and how
// that key's value says it holds.
type disableReason struct {
	label, key string
	holds      func(raw json.RawMessage, name string, unhandled noter) (holding, read bool)
}

// disableReasons are the reasons dhcp-state reports, in the order they are
// sent. A user's command is a flag; HA commands and a lost database
// connection are lists of the origins holding the service off, which hold
// while not empty.
var disableReasons = []disableReason{
	{"user", disabledByUserKey, flagHolds},
	{"local-command", disabledByLocalKey, originsHold},
	{"remote-command", disabledByRemoteKey, originsHold},
	{"db-connection", disabledByDBKey, originsHold},
}

// flagHolds reads a reason Kea reports as a boolean.
func flagHolds(raw json.RawMessage, name string, unhandled noter) (holding, read bool) {
	return field.Read[bool](raw, name, unhandled)
}

// originsHold reads a reason Kea reports as a list of origins, which holds
// while the list is not empty.
func originsHold(raw json.RawMessage, name string, unhandled noter) (holding, read bool) {
	list, read := field.Read[[]json.RawMessage](raw, name, unhandled)
	return len(list) > 0, read
}

// emitService sends whether the service is enabled, and each reason it is
// held disabled by, from the dhcp-state field of arguments. Enabled follows
// Kea's own globally-disabled, so a disable the exporter cannot explain still
// shows. Absent dhcp-state sends nothing.
func emitService(out chan<- prometheus.Metric, arguments map[string]json.RawMessage, unhandled noter) {
	state, ok := field.Read[map[string]json.RawMessage](arguments[serviceField], serviceField, unhandled)
	if !ok {
		return
	}
	if disabled, ok := field.Read[bool](state[globallyDisabledKey], path(serviceField, globallyDisabledKey), unhandled); ok {
		out <- prometheus.MustNewConstMetric(serviceEnabled, prometheus.GaugeValue, boolToFloat64(!disabled))
	}
	for _, reason := range disableReasons {
		if holding, ok := reason.holds(state[reason.key], path(serviceField, reason.key), unhandled); ok {
			out <- prometheus.MustNewConstMetric(serviceDisabledBy, prometheus.GaugeValue, boolToFloat64(holding), reason.label)
		}
	}
}
