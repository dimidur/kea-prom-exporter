package ha

// Which HA metrics a status payload yields, and when.
//
// One reason to change: when an HA metric is emitted, or what value it
// carries.

import "github.com/prometheus/client_golang/prometheus"

// emitReported sends the HA metrics that relationships report: whether the HA
// hook is loaded, then each relationship's state.
func emitReported(out chan<- prometheus.Metric, relationships []relationship) {
	// An absent HA hook and a failed status-get would both show up as missing
	// HA metrics. An explicit 0 distinguishes them without reading logs.
	out <- prometheus.MustNewConstMetric(enabled, prometheus.GaugeValue, boolToFloat64(len(relationships) > 0))

	ids := identities(relationships)
	for i, entry := range relationships {
		emitRelationship(out, entry, ids[i])
	}
}

// emitRelationship sends the metrics for one HA relationship, labelled with
// id.
func emitRelationship(out chan<- prometheus.Metric, entry relationship, id identity) {
	// Kea reports the first relationship's ha-mode in every entry, which is
	// harmless only because Kea requires them all to match
	// (docs/explanation/metrics.md, "HA relationship labels").
	out <- prometheus.MustNewConstMetric(
		localState, prometheus.GaugeValue, 1,
		id.relationship, id.peer, entry.HAServers.Local.State, entry.HAServers.Local.Role, entry.HAMode)

	// No remote half means no partner exists to describe. Zeroes would read
	// as "the partner is unreachable" rather than "there is no partner".
	if entry.HAServers.Remote != nil {
		emitPartner(out, entry.HAServers.Remote, id)
	}
}

// emitPartner sends the metrics describing a relationship's partner, as this
// server last heard from it, labelled with id.
func emitPartner(out chan<- prometheus.Metric, partner *partnerServer, id identity) {
	// The age is emitted only once the partner is in touch, alongside an
	// explicit in-touch signal (docs/explanation/metrics.md, "Partner metrics
	// before Kea has a partner state").
	if partner.InTouch {
		out <- prometheus.MustNewConstMetric(
			partnerLastContact, prometheus.GaugeValue, partner.Age, id.relationship, id.peer)
	}
	out <- prometheus.MustNewConstMetric(
		partnerInTouch, prometheus.GaugeValue, boolToFloat64(partner.InTouch), id.relationship, id.peer)

	// The state is emitted only once it is not empty; this gate and the one
	// on in-touch above are the same condition (docs/explanation/metrics.md,
	// "Partner metrics before Kea has a partner state").
	if partner.LastState != "" {
		out <- prometheus.MustNewConstMetric(
			partnerState, prometheus.GaugeValue, 1,
			id.relationship, id.peer, partner.LastState, partner.Role)
	}

	out <- prometheus.MustNewConstMetric(communicationInterrupted, prometheus.GaugeValue,
		boolToFloat64(partner.CommunicationInterrupted), id.relationship, id.peer)
}

// boolToFloat64 is 1 when value holds and 0 when it does not.
func boolToFloat64(value bool) float64 {
	if value {
		return 1
	}
	return 0
}
