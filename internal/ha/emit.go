package ha

// Which HA metrics a status payload yields, and when.
//
// One reason to change: when an HA metric is emitted, or what value it
// carries.

import (
	"encoding/json"
	"slices"

	"github.com/dimidur/kea-prom-exporter/internal/field"
	"github.com/prometheus/client_golang/prometheus"
)

// emitRelationships sends the HA metrics that relationships report: whether
// the HA hook is loaded, then each relationship's state, noting a state it
// does not know, or a number or scope list of the wrong type, to unhandled.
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
// labelled with id, noting a state it does not know, or a number or scope
// list of the wrong type, to unhandled.
func emitRelationship(out chan<- prometheus.Metric, reported relationship, id identity, unhandled noter) {
	localState.Emit(out, reported.HAServers.Local.State, unhandled, id.relationship, id.peer)

	// Kea reports the first relationship's ha-mode in every entry, which is
	// harmless only because Kea requires them all to match
	// (docs/explanation/metrics.md, "HA relationship labels").
	out <- prometheus.MustNewConstMetric(relationshipInfo, prometheus.GaugeValue, 1,
		id.relationship, id.peer, reported.HAMode, reported.HAServers.Local.Role, reported.partnerRole())

	emitScopes(out, reported, id, unhandled)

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

// emitScopes sends, for each half of reported, which of the relationship's
// candidate scopes that server serves, labelled with id; both halves cover
// the same candidates. The partner's half is sent only while what Kea
// recorded of it is current (docs/explanation/metrics.md, "Scopes served").
// A list of the wrong type sends nothing for its half and is noted to
// unhandled under its path.
func emitScopes(out chan<- prometheus.Metric, reported relationship, id identity, unhandled noter) {
	local := reported.HAServers.Local
	localScopes, localRead := field.Read[[]string](local.Scopes, localScopesField, unhandled)
	partner := reported.HAServers.Remote
	partnerScopes, partnerRead := partner.lastScopes(unhandled)

	candidates := reported.scopeCandidates(localScopes, partnerScopes)

	if localRead {
		emitServed(out, serverLocal, candidates, localScopes, id)
	}
	if partner.recordIsCurrent() && partnerRead {
		emitServed(out, serverPartner, candidates, partnerScopes, id)
	}
}

// lastScopes reads the scopes Kea last recorded partner serving, noting a
// list of the wrong type to unhandled; read is false when there is none to
// read. A nil partner, the remote half Kea omits, has none.
func (partner *partnerServer) lastScopes(unhandled noter) (scopes []string, read bool) {
	if partner == nil {
		return nil, false
	}
	return field.Read[[]string](partner.LastScopes, partnerScopesField, unhandled)
}

// recordIsCurrent reports whether what Kea recorded of partner still holds:
// Kea has a state for it, its last exchange with it did not fail, and
// communication with it is not interrupted. A nil partner, the remote half
// Kea omits, has no record.
func (partner *partnerServer) recordIsCurrent() bool {
	return partner != nil && partner.InTouch && partner.LastState != stateUnavailable && !partner.CommunicationInterrupted
}

// emitServed sends one scope_served series per candidate, labelled with id
// and server: 1 for a candidate in served, 0 for the others.
func emitServed(out chan<- prometheus.Metric, server string, candidates, served []string, id identity) {
	for _, scope := range candidates {
		out <- prometheus.MustNewConstMetric(scopeServed, prometheus.GaugeValue,
			boolToFloat64(slices.Contains(served, scope)), id.relationship, id.peer, server, scope)
	}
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
