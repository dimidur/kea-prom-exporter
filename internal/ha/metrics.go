// Package ha is what the exporter exports from Kea's HA hook: whether it is
// loaded, and each HA relationship as this peer sees it, its partner
// included.
package ha

// The HA metric families.
//
// One reason to change: what the exporter calls the HA metrics, or how it
// describes them.
//
// Why the labels are derived the way they are is in
// docs/explanation/metrics.md, under "HA relationship labels".

import (
	"github.com/dimidur/kea-prom-exporter/internal/stateset"
	"github.com/prometheus/client_golang/prometheus"
)

// namespace prefixes the metric families that describe Kea's DHCPv4 service.
const namespace = "kea_dhcp4"

// stateUnavailable is the state Kea records for a partner it failed to
// reach.
const stateUnavailable = "unavailable"

// The values of scope_served's server label: this peer, or its partner.
const (
	serverLocal   = "local"
	serverPartner = "partner"
)

// states are the HA states Kea knows, in the order Kea lists them
// (ha_service_states.cc).
var states = []string{
	"backup", "communication-recovery", "hot-standby", "load-balancing",
	"in-maintenance", "partner-down", "partner-in-maintenance",
	"passive-backup", "ready", "syncing", "terminated", "waiting",
	stateUnavailable,
}

// relationshipLabels is the label names relationship and peer, the pair that
// identifies a relationship, followed by labelNames.
func relationshipLabels(labelNames ...string) []string {
	out := make([]string, 0, 2+len(labelNames))
	out = append(out, "relationship", "peer")
	return append(out, labelNames...)
}

var (
	// enabled describes the daemon, not any one relationship: it answers "is
	// the HA hook loaded", which is still meaningful when there are no
	// relationships to name. It is deliberately the only unlabelled HA
	// metric.
	enabled = prometheus.NewDesc(namespace+"_ha_enabled",
		"1 when Kea reports an HA relationship, 0 when the HA hook is not loaded.", nil, nil)
	localState = stateset.NewFamily(namespace+"_ha_local_state",
		"HA state of this peer: 1 for the current state, 0 for the others. Absent while Kea reports an empty state, one it cannot name.",
		localStateField, states, relationshipLabels()...)
	partnerState = stateset.NewFamily(namespace+"_ha_partner_state",
		"HA state of the partner as this peer last recorded it: 1 for the current state, 0 for the others. Absent until Kea has a state for the partner, because it reports an empty state until then.",
		partnerStateField, states, relationshipLabels()...)
	relationshipInfo = prometheus.NewDesc(namespace+"_ha_relationship_info",
		"An HA relationship as this peer sees it: its mode, this peer's role and the partner's, empty without a partner (info-metric; value always 1).",
		relationshipLabels("mode", "role", "partner_role"), nil)
	partnerLastContact = prometheus.NewDesc(namespace+"_ha_partner_last_contact_seconds",
		"Seconds since this peer's last successful heartbeat to the HA partner, or since the HA service started if none has succeeded. Absent until Kea has a state for the partner.",
		relationshipLabels(), nil)
	partnerInTouch = prometheus.NewDesc(namespace+"_ha_partner_in_touch",
		"1 once Kea has a state for the HA partner, including unavailable after a failed heartbeat, else 0.", relationshipLabels(), nil)
	communicationInterrupted = prometheus.NewDesc(namespace+"_ha_communication_interrupted",
		"1 if HA communication with the partner is interrupted, else 0.", relationshipLabels(), nil)
	partnerClockSkew = prometheus.NewDesc(namespace+"_ha_partner_clock_skew_seconds",
		"The HA partner's clock minus this peer's, in seconds; Kea warns above 30 and terminates HA above 60. Absent until Kea has a state for the partner, and while Kea reports it as null: before it is measured, and while the partner is unavailable.",
		relationshipLabels(), nil)
	partnerUnackedClients = prometheus.NewDesc(namespace+"_ha_partner_unacked_clients",
		"Clients this peer has seen the HA partner leave unanswered while communication is interrupted, among the traffic this peer does not serve; a hot-standby primary normally serves it all and reports 0. Absent until Kea has a state for the partner.",
		relationshipLabels(), nil)
	partnerUnackedClientsLeft = prometheus.NewDesc(namespace+"_ha_partner_unacked_clients_left",
		"How many more clients must go unanswered before Kea's failure detection counts the HA partner as down: max-unacked-clients minus those unanswered, plus one, while communication is interrupted, else 0. A hot-standby primary fails over without it. Absent until Kea has a state for the partner.",
		relationshipLabels(), nil)
	partnerConnectingClients = prometheus.NewDesc(namespace+"_ha_partner_connecting_clients",
		"Clients this peer has seen trying to reach the HA partner while communication is interrupted, among the traffic this peer does not serve; a hot-standby primary normally serves it all and reports 0. Absent until Kea has a state for the partner.",
		relationshipLabels(), nil)
	partnerAnalyzedPackets = prometheus.NewDesc(namespace+"_ha_partner_analyzed_packets",
		"Packets this peer has analysed to judge whether the HA partner still answers, since it last heard from it, among the traffic this peer does not serve; a hot-standby primary normally serves it all and reports 0. Absent until Kea has a state for the partner.",
		relationshipLabels(), nil)
	scopeServed = prometheus.NewDesc(namespace+"_ha_scope_served",
		"1 when the server serves the HA scope, else 0: server=\"local\" for this peer, server=\"partner\" for the partner as this peer last heard from it. One series per scope: each primary's and secondary's name, and any other name Kea reports. The partner's series are absent until Kea has a state for the partner, and while Kea's record of its scopes may be stale: while Kea records it as unavailable, and while communication is interrupted.",
		relationshipLabels("server", "scope"), nil)
)

// families is every HA metric family, in a fixed order.
var families = []*prometheus.Desc{
	enabled, localState.Desc(), partnerState.Desc(), relationshipInfo,
	partnerLastContact, partnerInTouch, communicationInterrupted,
	partnerClockSkew, partnerUnackedClients, partnerUnackedClientsLeft,
	partnerConnectingClients, partnerAnalyzedPackets, scopeServed,
}
