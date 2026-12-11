package collect

// Which HA metrics a status payload yields, and when.
//
// One reason to change: when an HA metric is emitted, or what value it
// carries.

import (
	"slices"

	"github.com/prometheus/client_golang/prometheus"
)

// emitRelationships sends the HA metrics that relationships report: whether
// the HA hook is loaded, then each relationship's state, noting what it
// cannot read to unhandled.
func emitRelationships(out chan<- prometheus.Metric, relationships []relationship, unhandled noter) {
	// An absent HA hook and a failed status-get would both show up as missing
	// HA metrics. An explicit 0 distinguishes them without reading logs.
	out <- prometheus.MustNewConstMetric(haEnabled, prometheus.GaugeValue, boolToFloat64(len(relationships) > 0))

	ids := identities(relationships)
	for i, reported := range relationships {
		emitRelationship(out, reported, ids[i], unhandled)
	}
}

// emitRelationship sends the metrics for reported, one HA relationship,
// labelled with id, noting what it cannot read to unhandled.
func emitRelationship(out chan<- prometheus.Metric, reported relationship, id identity, unhandled noter) {
	localState.emit(out, reported.HAServers.Local.State, unhandled, id.relationship, id.peer)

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
// server last heard from it, labelled with id, noting what it cannot read to
// unhandled.
func emitPartner(out chan<- prometheus.Metric, partner *partnerServer, id identity, unhandled noter) {
	// The age and the partner's measurements are emitted only once the
	// partner is in touch, alongside an explicit in-touch signal
	// (docs/explanation/metrics.md, "Partner metrics before Kea has a partner
	// state").
	if partner.InTouch {
		out <- prometheus.MustNewConstMetric(
			partnerLastContact, prometheus.GaugeValue, partner.Age, id.relationship, id.peer)
		halfNoter := pathNoter{field: partnerHalfPath, noter: unhandled}
		for _, measurement := range partnerMeasurements {
			emitNumber(out, partner.RawFields, measurement, halfNoter, id.relationship, id.peer)
		}
	}
	out <- prometheus.MustNewConstMetric(
		partnerInTouch, prometheus.GaugeValue, boolToFloat64(partner.InTouch), id.relationship, id.peer)

	// The StateSet sends nothing for an empty state, which is what Kea
	// reports until it has a partner state: the same condition as the
	// in-touch gate above (docs/explanation/metrics.md, "Partner metrics
	// before Kea has a partner state").
	partnerState.emit(out, partner.LastState, unhandled, id.relationship, id.peer)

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
	localScopes, localRead := readField[[]string](local.Scopes, localScopesField, unhandled)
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

// recordIsCurrent reports whether what Kea recorded of partner still holds:
// Kea has a state for it, its last exchange with it did not fail, and
// communication with it is not interrupted. A nil partner, the remote half
// Kea omits, has no record.
func (partner *partnerServer) recordIsCurrent() bool {
	return partner != nil && partner.InTouch && partner.LastState != haStateUnavailable && !partner.CommunicationInterrupted
}

// emitServed sends one scope_served series per candidate, labelled with id
// and server: 1 for a candidate in served, 0 for the others.
func emitServed(out chan<- prometheus.Metric, server string, candidates, served []string, id identity) {
	for _, scope := range candidates {
		out <- prometheus.MustNewConstMetric(scopeServed, prometheus.GaugeValue,
			boolToFloat64(slices.Contains(served, scope)), id.relationship, id.peer, server, scope)
	}
}

// partnerMeasurements are the fields of the partner's half that hold its
// clock skew and its failure-detection counts, each exported as Kea reports
// it.
var partnerMeasurements = []numberField{
	{"clock-skew", partnerClockSkew, asReported},
	{"unacked-clients", partnerUnackedClients, asReported},
	{"unacked-clients-left", partnerUnackedClientsLeft, asReported},
	{"connecting-clients", partnerConnectingClients, asReported},
	{"analyzed-packets", partnerAnalyzedPackets, asReported},
}
