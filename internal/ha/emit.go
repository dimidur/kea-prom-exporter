package ha

// Which HA metrics a status payload yields, and when.
//
// One reason to change: when an HA metric is emitted, or what value it
// carries.

import (
	"encoding/json"

	"github.com/dimidur/kea-prom-exporter/internal/field"
	"github.com/prometheus/client_golang/prometheus"
)

// emitRelationships sends the HA metrics that relationships report: whether
// the HA hook is loaded, then each relationship's state, noting a state it
// does not know, or a partner's number of the wrong type, to unhandled.
func emitRelationships(out chan<- prometheus.Metric, relationships []relationship, unhandled noter) {
	// An absent HA hook and a failed status-get would both show up as missing
	// HA metrics. An explicit 0 distinguishes them without reading logs.
	out <- prometheus.MustNewConstMetric(enabled, prometheus.GaugeValue, boolToFloat64(len(relationships) > 0))

	ids := identities(relationships)
	for i, reported := range relationships {
		emitRelationship(out, reported, ids[i], unhandled)
	}
}

// emitRelationship sends the metrics for reported, one HA relationship,
// labelled with id, noting a state it does not know, or a partner's number
// of the wrong type, to unhandled.
func emitRelationship(out chan<- prometheus.Metric, reported relationship, id identity, unhandled noter) {
	localState.Emit(out, reported.HAServers.Local.State, unhandled, id.relationship, id.peer)

	// Kea reports the first relationship's ha-mode in every entry, which is
	// harmless only because Kea requires them all to match
	// (docs/explanation/metrics.md, "HA relationship labels").
	out <- prometheus.MustNewConstMetric(relationshipInfo, prometheus.GaugeValue, 1,
		id.relationship, id.peer, reported.HAMode, reported.HAServers.Local.Role, reported.partnerRole())

	// No remote half means no partner exists to describe. Zeroes would read
	// as "the partner is unreachable" rather than "there is no partner".
	if reported.HAServers.Remote != nil {
		emitPartner(out, reported.HAServers.Remote, id, unhandled)
	}
}

// emitPartner sends the metrics describing a relationship's partner, as this
// server last heard from it, labelled with id, noting a state it does not
// know, or a number of the wrong type, to unhandled.
func emitPartner(out chan<- prometheus.Metric, partner *partnerServer, id identity, unhandled noter) {
	// The age and the partner's numbers are emitted only once the partner is
	// in touch, alongside an explicit in-touch signal
	// (docs/explanation/metrics.md, "Partner metrics before Kea has a partner
	// state").
	if partner.InTouch {
		out <- prometheus.MustNewConstMetric(
			partnerLastContact, prometheus.GaugeValue, partner.Age, id.relationship, id.peer)
		for _, number := range partnerNumbers {
			emitNumber(out, partner, number, id, unhandled)
		}
	}
	out <- prometheus.MustNewConstMetric(
		partnerInTouch, prometheus.GaugeValue, boolToFloat64(partner.InTouch), id.relationship, id.peer)

	// The StateSet sends nothing for an empty state, which is what Kea
	// reports until it has a partner state: the same condition as the
	// in-touch gate above (docs/explanation/metrics.md, "Partner metrics
	// before Kea has a partner state").
	partnerState.Emit(out, partner.LastState, unhandled, id.relationship, id.peer)

	out <- prometheus.MustNewConstMetric(communicationInterrupted, prometheus.GaugeValue,
		boolToFloat64(partner.CommunicationInterrupted), id.relationship, id.peer)
}

// partnerNumber is a field of the partner's half that holds one number: its
// path, the family it is exported as, and how to find it in a partner.
type partnerNumber struct {
	path   string
	family *prometheus.Desc
	in     func(partner *partnerServer) json.RawMessage
}

// partnerNumbers are the partner's clock skew and its failure-detection
// counts.
var partnerNumbers = []partnerNumber{
	{partnerClockSkewField, partnerClockSkew,
		func(partner *partnerServer) json.RawMessage { return partner.ClockSkew }},
	{partnerUnackedClientsField, partnerUnackedClients,
		func(partner *partnerServer) json.RawMessage { return partner.UnackedClients }},
	{partnerUnackedClientsLeftField, partnerUnackedClientsLeft,
		func(partner *partnerServer) json.RawMessage { return partner.UnackedClientsLeft }},
	{partnerConnectingClientsField, partnerConnectingClients,
		func(partner *partnerServer) json.RawMessage { return partner.ConnectingClients }},
	{partnerAnalyzedPacketsField, partnerAnalyzedPackets,
		func(partner *partnerServer) json.RawMessage { return partner.AnalyzedPackets }},
}

// emitNumber sends the number in source's field of partner as source's
// family, labelled with id. A number Kea leaves out sends nothing, and a
// value that is not a number is noted to unhandled under the field's path.
func emitNumber(out chan<- prometheus.Metric, partner *partnerServer, source partnerNumber, id identity, unhandled noter) {
	if number, ok := field.Read[float64](source.in(partner), source.path, unhandled); ok {
		out <- prometheus.MustNewConstMetric(source.family, prometheus.GaugeValue, number, id.relationship, id.peer)
	}
}

// boolToFloat64 is 1 when value holds and 0 when it does not.
func boolToFloat64(value bool) float64 {
	if value {
		return 1
	}
	return 0
}
