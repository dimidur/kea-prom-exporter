package status

// The metric families status-get's own fields are exported as, the fields of
// the reply each is read from, and the count of fields the part cannot read.
//
// One reason to change: what the exporter calls the daemon's health metrics,
// how it describes them, or which field of Kea's reply feeds them.

import (
	"github.com/dimidur/kea-prom-exporter/internal/kea"
	"github.com/dimidur/kea-prom-exporter/internal/scrape"
	"github.com/dimidur/kea-prom-exporter/internal/stateset"
	"github.com/prometheus/client_golang/prometheus"
)

// The fields of status-get the daemon's health is read from. A field the part
// cannot read is noted under its path (path).
const (
	socketsField        = "sockets"
	socketsStatusKey    = "status"
	socketsErrorsKey    = "errors"
	serviceField        = "dhcp-state"
	globallyDisabledKey = "globally-disabled"
	disabledByUserKey   = "disabled-by-user"
	disabledByLocalKey  = "disabled-by-local-command"
	disabledByRemoteKey = "disabled-by-remote-command"
	disabledByDBKey     = "disabled-by-db-connection"
)

// path is the name a key of field is noted under.
func path(field, key string) string { return field + "." + key }

// socketStates are the states Kea reports for the daemon's DHCP sockets, all
// of them together.
var socketStates = []string{"ready", "retrying", "failed"}

var (
	socketsState = stateset.NewFamily(kea.ServiceNamespace+"_sockets_state",
		"State of the daemon's DHCP sockets, all of them together: 1 for the current state, 0 for the others.",
		path(socketsField, socketsStatusKey), socketStates)
	socketsErrors = prometheus.NewDesc(kea.ServiceNamespace+"_sockets_errors",
		"Number of errors Kea reports across the daemon's DHCP sockets; 0 when they are ready.", nil, nil)
	serviceEnabled = prometheus.NewDesc(kea.ServiceNamespace+"_service_enabled",
		"1 when the DHCP service is enabled, 0 when Kea holds it disabled; "+kea.ServiceNamespace+"_service_disabled_by says why.",
		nil, nil)
	serviceDisabledBy = prometheus.NewDesc(kea.ServiceNamespace+"_service_disabled_by",
		"1 for each reason Kea holds the DHCP service disabled for, else 0; several can hold at once.",
		[]string{"reason"}, nil)
)

// unhandledFields counts the distinct fields of status-get, and states in
// them, the part cannot read.
var unhandledFields = prometheus.NewDesc(scrape.ExporterNamespace+"_unhandled_status_fields",
	"Number of distinct fields of Kea's status-get reply, or states in them, seen that this exporter cannot read: a state it does not know, or a value of the wrong type.",
	nil, nil)

// healthFamilies is every family status-get's own fields are exported as, and
// the unhandled count, in the order they are described.
var healthFamilies = []*prometheus.Desc{
	socketsState.Desc(), socketsErrors, serviceEnabled, serviceDisabledBy, unhandledFields,
}
