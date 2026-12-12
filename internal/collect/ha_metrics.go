package collect

// The HA metric families: whether Kea's HA hook is loaded, and each HA
// relationship as this peer sees it, its partner included.
//
// One reason to change: what the exporter calls the HA metrics, or how it
// describes them.
//
// Why the labels are derived the way they are is in
// docs/explanation/metrics.md, under "HA relationship labels".

import "github.com/prometheus/client_golang/prometheus"

// The values of scope_served's server label: this peer, or its partner.
const (
	serverLocal   = "local"
	serverPartner = "partner"
)

// relationshipLabels is the label names relationship and peer, the pair that
// identifies a relationship, followed by labelNames.
func relationshipLabels(labelNames ...string) []string {
	out := make([]string, 0, 2+len(labelNames))
	out = append(out, "relationship", "peer")
	return append(out, labelNames...)
}

var (
	// haEnabled describes the daemon, not any one relationship: it answers
	// "is the HA hook loaded", which is still meaningful when there are no
	// relationships to name. It is deliberately the only unlabelled HA
	// metric.
	haEnabled = prometheus.NewDesc(dhcp4Namespace+"_ha_enabled",
		"1 when Kea reports an HA relationship, 0 when the HA hook is not loaded.", nil, nil)
	localState = newStateSet(dhcp4Namespace+"_ha_local_state",
		"HA state of this peer: 1 for the current state, 0 for the others. Absent while Kea reports an empty state, one it cannot name.",
		localStateField, knownHAStates, relationshipLabels()...)
	partnerState = newStateSet(dhcp4Namespace+"_ha_partner_state",
		"HA state of the partner as this peer last recorded it: 1 for the current state, 0 for the others. Absent until Kea has a state for the partner, because it reports an empty state until then.",
		partnerStateField, knownHAStates, relationshipLabels()...)
	relationshipInfo = prometheus.NewDesc(dhcp4Namespace+"_ha_relationship_info",
		"An HA relationship as this peer sees it: its mode, this peer's role and the partner's, empty without a partner (info-metric; value always 1).",
		relationshipLabels("mode", "role", "partner_role"), nil)
	partnerLastContact = prometheus.NewDesc(dhcp4Namespace+"_ha_partner_last_contact_seconds",
		"Seconds since this peer's last successful heartbeat to the HA partner, or since the HA service started if none has succeeded. Absent until Kea has a state for the partner.",
		relationshipLabels(), nil)
	partnerInTouch = prometheus.NewDesc(dhcp4Namespace+"_ha_partner_in_touch",
		"1 once Kea has a state for the HA partner, including unavailable after a failed heartbeat, else 0.", relationshipLabels(), nil)
	communicationInterrupted = prometheus.NewDesc(dhcp4Namespace+"_ha_communication_interrupted",
		"1 if HA communication with the partner is interrupted, else 0.", relationshipLabels(), nil)
	partnerClockSkew = prometheus.NewDesc(dhcp4Namespace+"_ha_partner_clock_skew_seconds",
		"The HA partner's clock minus this peer's, in seconds; Kea warns above 30 and terminates HA above 60. Absent until Kea has a state for the partner, and while Kea reports it as null: before it is measured, and while the partner is unavailable.",
		relationshipLabels(), nil)
	partnerUnackedClients = prometheus.NewDesc(dhcp4Namespace+"_ha_partner_unacked_clients",
		"Clients this peer has seen the HA partner leave unanswered while communication is interrupted, among the traffic this peer does not serve; a hot-standby primary normally serves it all and reports 0. Absent until Kea has a state for the partner.",
		relationshipLabels(), nil)
	partnerUnackedClientsLeft = prometheus.NewDesc(dhcp4Namespace+"_ha_partner_unacked_clients_left",
		"How many more clients must go unanswered before Kea's failure detection counts the HA partner as down: max-unacked-clients minus those unanswered, plus one, while communication is interrupted, else 0. A hot-standby primary fails over without it. Absent until Kea has a state for the partner.",
		relationshipLabels(), nil)
	partnerConnectingClients = prometheus.NewDesc(dhcp4Namespace+"_ha_partner_connecting_clients",
		"Clients this peer has seen trying to reach the HA partner while communication is interrupted, among the traffic this peer does not serve; a hot-standby primary normally serves it all and reports 0. Absent until Kea has a state for the partner.",
		relationshipLabels(), nil)
	partnerAnalyzedPackets = prometheus.NewDesc(dhcp4Namespace+"_ha_partner_analyzed_packets",
		"Packets this peer has analysed to judge whether the HA partner still answers, since it last heard from it, among the traffic this peer does not serve; a hot-standby primary normally serves it all and reports 0. Absent until Kea has a state for the partner.",
		relationshipLabels(), nil)
	scopeServed = prometheus.NewDesc(dhcp4Namespace+"_ha_scope_served",
		"1 when the server serves the HA scope, else 0: server=\"local\" for this peer, server=\"partner\" for the partner as this peer last heard from it. One series per scope: each primary's and secondary's name, and any other name Kea reports. The partner's series are absent until Kea has a state for the partner, and while Kea's record of its scopes may be stale: while Kea records it as unavailable, and while communication is interrupted.",
		relationshipLabels("server", "scope"), nil)
)

// haFamilies is every HA metric family, in a fixed order.
var haFamilies = []*prometheus.Desc{
	haEnabled, localState.descriptor(), partnerState.descriptor(), relationshipInfo,
	partnerLastContact, partnerInTouch, communicationInterrupted,
	partnerClockSkew, partnerUnackedClients, partnerUnackedClientsLeft,
	partnerConnectingClients, partnerAnalyzedPackets, scopeServed,
}

// describeHA sends every HA metric family.
func describeHA(out chan<- *prometheus.Desc) {
	for _, family := range haFamilies {
		out <- family
	}
}
