package collect

// Mapping from the statistic names Kea reports onto this exporter's metrics.
//
// One reason to change: Kea renamed, added, or removed a statistic.
// The metric each statistic is exported as lives in statistics_metrics.go,
// which changes for a different reason: what the exporter calls that metric
// and how it describes it. How a name is matched to a table entry, and its
// labels found, is statistics_classify.go.
//
// Why a given statistic is exported, not exported, or split across two
// metrics is in docs/explanation/metrics.md. The comments below say only
// what is needed to edit an entry correctly.

import (
	"slices"
	"strings"
)

// statisticMapping is what a statistic of a fixed name is exported as: the
// metric it feeds, plus the label values its name stands for. A nil metric is
// a statistic deliberately not exported, which is distinct from one with no
// mapping, so a considered omission is not reported as a gap.
//
// Fixed labels exist because several Kea statistics differ only in their
// name and belong on one metric under different labels:
// v4-allocation-fail-no-pools is the "no-pools" cause of the same counter
// that v4-allocation-fail is the "attempts-exhausted" cause of.
type statisticMapping struct {
	metric      *statisticMetric
	fixedLabels []string
}

// notExportedMetric is the metric of a statistic deliberately not exported:
// none.
var notExportedMetric *statisticMetric

// notExported is the mapping of a statistic deliberately not exported.
var notExported = statisticMapping{metric: notExportedMetric}

// exactStatisticNames covers statistics Kea reports under a fixed name.
//
// A statistic for a metric that exists already is one entry here. A new
// metric is also a variable in statistics_metrics.go for the entry to point
// at.
var exactStatisticNames = map[string]statisticMapping{
	// Grand totals, and totals of the per-subnet series exported instead
	// (docs/explanation/metrics.md, "Totals of other series are not exported").
	"pkt4-received":            notExported,
	"pkt4-sent":                notExported,
	"assigned-addresses":       notExported,
	"declined-addresses":       notExported,
	"v4-lease-reuses":          notExported,
	"v4-reservation-conflicts": notExported,

	// Lifetime counters, exported beside their per-subnet breakdowns because
	// a configuration change resets only the per-subnet ones
	// (docs/explanation/metrics.md, "Counters Kea resets on reconfiguration").
	"cumulative-assigned-addresses": {metric: metricAssignments},
	"reclaimed-leases":              {metric: metricLeasesReclaimed},
	"reclaimed-declined-addresses":  {metric: metricDeclinedReclaimed},

	// Exported from the server-wide keys, where the address gauges come from
	// the per-subnet ones, and as two metrics rather than one labelled metric
	// (docs/explanation/metrics.md, "Allocation failures are two metrics").
	"v4-allocation-fail-shared-network": {metric: metricAllocFailByScope, fixedLabels: []string{"shared-network"}},
	"v4-allocation-fail-subnet":         {metric: metricAllocFailByScope, fixedLabels: []string{"subnet"}},
	"v4-allocation-fail-no-pools":       {metric: metricAllocFailByCause, fixedLabels: []string{"no-pools"}},
	"v4-allocation-fail":                {metric: metricAllocFailByCause, fixedLabels: []string{"attempts-exhausted"}},

	// Counts the same failures as the by-cause metric
	// (docs/explanation/metrics.md, "Allocation failures are two metrics").
	"v4-allocation-fail-classes": notExported,

	// The total, and below it the reasons that sum to it, as their own metric
	// rather than a label on the total (docs/explanation/metrics.md, "Drop
	// reasons and the drop total").
	"pkt4-receive-drop": {metric: metricPacketsDropped},

	"pkt4-queue-full":        {metric: metricDropReason, fixedLabels: []string{"queue-full"}},
	"pkt4-parse-failed":      {metric: metricDropReason, fixedLabels: []string{"parse-failed"}},
	"pkt4-processing-failed": {metric: metricDropReason, fixedLabels: []string{"processing-failed"}},
	"pkt4-service-disabled":  {metric: metricDropReason, fixedLabels: []string{"service-disabled"}},
	"pkt4-admin-filtered":    {metric: metricDropReason, fixedLabels: []string{"admin-filtered"}},
	"pkt4-limit-exceeded":    {metric: metricDropReason, fixedLabels: []string{"limit-exceeded"}},
	"pkt4-rfc-violation":     {metric: metricDropReason, fixedLabels: []string{"rfc-violation"}},
	"pkt4-not-for-us":        {metric: metricDropReason, fixedLabels: []string{"not-for-us"}},
	"pkt4-duplicate":         {metric: metricDropReason, fixedLabels: []string{"duplicate"}},
}

// subnetMapping is what the statistic of a `subnet[N].<suffix>` key is
// exported as: its mapping, labelled with the subnet ID before its fixed
// labels, and whether Kea reports it for a subnet only from the subnet's
// first count, so that a configured subnet Kea leaves it out for is
// exported at 0 (statistics_unreported.go).
type subnetMapping struct {
	statisticMapping
	zeroUntilReported bool
}

// bySubnet is the mapping of a per-subnet statistic exported as metric, a
// nil one for a statistic deliberately not exported, labelled with the
// subnet ID and then fixedLabels.
func bySubnet(metric *statisticMetric, fixedLabels ...string) subnetMapping {
	return subnetMapping{statisticMapping: statisticMapping{metric: metric, fixedLabels: fixedLabels}}
}

// bySubnetFromFirstCount is bySubnet(metric, fixedLabels...) for a
// statistic Kea reports for a subnet only from its first count, so exported
// at 0 for a configured subnet until then.
func bySubnetFromFirstCount(metric *statisticMetric, fixedLabels ...string) subnetMapping {
	mapping := bySubnet(metric, fixedLabels...)
	mapping.zeroUntilReported = true
	return mapping
}

// subnetSuffixes covers the suffix of a `subnet[N].<suffix>` key: what its
// statistic is exported as.
var subnetSuffixes = map[string]subnetMapping{
	"assigned-addresses": bySubnet(metricAddressesAssigned),
	"total-addresses":    bySubnet(metricAddressesCapacity),
	"declined-addresses": bySubnet(metricAddressesDeclined),

	// Breakdowns of the lifetime counters in exactStatisticNames
	// (docs/explanation/metrics.md, "Counters Kea resets on reconfiguration").
	"cumulative-assigned-addresses": bySubnet(metricAssignmentsBySubnet),
	"reclaimed-leases":              bySubnet(metricLeasesReclaimedBySubnet),
	"reclaimed-declined-addresses":  bySubnet(metricDeclinedReclaimedBySubnet),

	// Exported per subnet only: their server-wide keys are the sum, not
	// exported in exactStatisticNames.
	"v4-lease-reuses":          bySubnet(metricLeaseReuses),
	"v4-reservation-conflicts": bySubnet(metricReservationConflicts),

	// Breakdowns of the server-wide allocation failures, as the same two
	// metrics (docs/explanation/metrics.md, "Allocation failures are two
	// metrics"), which Kea reports for a subnet only from its first
	// ("Per-subnet allocation failures start at 0").
	"v4-allocation-fail-shared-network": bySubnetFromFirstCount(metricAllocFailBySubnetAndScope, "shared-network"),
	"v4-allocation-fail-subnet":         bySubnetFromFirstCount(metricAllocFailBySubnetAndScope, "subnet"),
	"v4-allocation-fail-no-pools":       bySubnetFromFirstCount(metricAllocFailBySubnetAndCause, "no-pools"),
	"v4-allocation-fail":                bySubnetFromFirstCount(metricAllocFailBySubnetAndCause, "attempts-exhausted"),

	// Counts the same failures as the by-cause metric, as server-wide.
	"v4-allocation-fail-classes": bySubnet(notExportedMetric),
}

// poolSuffixes covers the suffix of a `subnet[N].pool[P].<suffix>` key: what
// the statistic of the pools of pool-id P in subnet N is exported as, labelled
// with the subnet ID and the pool-id. Each is a metric of its own, beside the
// per-subnet one that already counts every pool (docs/explanation/metrics.md,
// "Totals of other series are not exported").
var poolSuffixes = map[string]statisticMapping{
	"total-addresses":               {metric: metricAddressesCapacityByPool},
	"assigned-addresses":            {metric: metricAddressesAssignedByPool},
	"declined-addresses":            {metric: metricAddressesDeclinedByPool},
	"cumulative-assigned-addresses": {metric: metricAssignmentsByPool},
	"reclaimed-leases":              {metric: metricLeasesReclaimedByPool},
	"reclaimed-declined-addresses":  {metric: metricDeclinedReclaimedByPool},
}

// packetSuffixes covers the suffix of a `pkt4-<op><suffix>` key: the metric
// its statistic is exported as, labelled with the operation alone.
var packetSuffixes = map[string]*statisticMetric{
	"-received": metricPacketsReceived,
	"-sent":     metricPacketsSent,
}

// exportedStatisticMetrics is every metric an entry of the tables exports a
// statistic as, each once, in order of name.
func exportedStatisticMetrics() []*statisticMetric {
	var metrics []*statisticMetric
	add := func(exported *statisticMetric) {
		if exported != nil && !slices.Contains(metrics, exported) {
			metrics = append(metrics, exported)
		}
	}
	for _, entry := range exactStatisticNames {
		add(entry.metric)
	}
	for _, entry := range subnetSuffixes {
		add(entry.metric)
	}
	for _, entry := range poolSuffixes {
		add(entry.metric)
	}
	for _, exported := range packetSuffixes {
		add(exported)
	}
	slices.SortFunc(metrics, func(left, right *statisticMetric) int { return strings.Compare(left.name, right.name) })
	return metrics
}
