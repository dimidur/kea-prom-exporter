// Package ha is what the exporter exports from Kea's HA hook: whether it is
// loaded, and the state of each HA relationship and its partner.
package ha

// The HA metric families.
//
// One reason to change: what the exporter calls the HA metrics, or how it
// describes them.
//
// Why the labels are derived the way they are is in
// docs/explanation/metrics.md, under "HA relationship labels".

import (
	"github.com/dimidur/kea-prom-exporter/internal/kea"
	"github.com/prometheus/client_golang/prometheus"
)

// relationshipLabels prefixes a relationship-scoped HA metric's labels with
// the pair identifying which relationship a sample belongs to. ha_enabled is
// the one HA metric that does not use it, describing the daemon rather than a
// relationship.
func relationshipLabels(extra ...string) []string {
	out := make([]string, 0, 2+len(extra))
	out = append(out, "relationship", "peer")
	return append(out, extra...)
}

var (
	// enabled describes the daemon, not any one relationship: it answers "is
	// the HA hook loaded", which is still meaningful when there are no
	// relationships to name. It is deliberately the only unlabelled HA
	// metric.
	enabled = prometheus.NewDesc(kea.ServiceNamespace+"_ha_enabled",
		"1 when Kea reports an HA relationship, 0 when the HA hook is not loaded.", nil, nil)
	localState = prometheus.NewDesc(kea.ServiceNamespace+"_ha_local_state_info",
		"HA state of this peer (info-metric; value always 1; state in label).", relationshipLabels("state", "role", "mode"), nil)
	partnerState = prometheus.NewDesc(kea.ServiceNamespace+"_ha_partner_state_info",
		"HA state of the partner as this peer last recorded it (info-metric; value always 1). Absent until Kea has a state for the partner, because it reports an empty state until then.",
		relationshipLabels("state", "role"), nil)
	partnerLastContact = prometheus.NewDesc(kea.ServiceNamespace+"_ha_partner_last_contact_seconds",
		"Seconds since this peer's last successful heartbeat to the HA partner, or since the HA service started if none has succeeded. Absent until Kea has a state for the partner.",
		relationshipLabels(), nil)
	partnerInTouch = prometheus.NewDesc(kea.ServiceNamespace+"_ha_partner_in_touch",
		"1 once Kea has a state for the HA partner, including unavailable after a failed heartbeat, else 0.", relationshipLabels(), nil)
	communicationInterrupted = prometheus.NewDesc(kea.ServiceNamespace+"_ha_communication_interrupted",
		"1 if HA communication with the partner is interrupted, else 0.", relationshipLabels(), nil)
)

// families is every HA metric family, in the order they are described.
var families = []*prometheus.Desc{
	enabled, localState, partnerState, partnerLastContact, partnerInTouch, communicationInterrupted,
}
