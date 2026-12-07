package stats

// Mapping from the statistic names Kea reports onto this exporter's metrics.
//
// One reason to change: Kea renamed, added, or removed a statistic.
// The metric each statistic is exported as lives in metrics.go, which
// changes for a different reason: what the exporter calls that metric and
// how it describes it.
//
// Why a given statistic is exported, not exported, or split across two
// metrics is in docs/explanation/metrics.md. The comments below say only
// what is needed to edit an entry correctly.

import (
	"slices"
	"strings"
)

// mapping is what a statistic is exported as: the metric it feeds, plus any
// label values the key itself does not supply. A nil metric is a statistic
// deliberately not exported, which is distinct from one with no mapping, so
// a considered omission is not reported as a gap.
//
// Only exactNames uses fixedLabels; the other tables derive their single
// label from the key. It exists because several Kea statistics differ only in
// their name and belong on one metric under different labels:
// v4-allocation-fail-no-pools is the "no-pools" cause of the same counter
// that v4-allocation-fail is the "attempts-exhausted" cause of.
type mapping struct {
	metric      *metric
	fixedLabels []string
}

// notExported is the mapping of a statistic deliberately not exported.
var notExported = mapping{}

// exactNames covers statistics Kea reports under a fixed name.
//
// A statistic for a metric that exists already is one entry here. A new
// metric is also a variable in metrics.go for the entry to point at.
var exactNames = map[string]mapping{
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

// subnetSuffixes covers the suffix of a `subnet[N].<suffix>` key. The subnet
// ID is the only label; entries do not use fixedLabels, and classifySubnet
// does not consult it.
//
// Allocation failures are handled on the global keys instead; see exactNames.
var subnetSuffixes = map[string]mapping{
	"assigned-addresses": {metric: metricAddressesAssigned},
	"total-addresses":    {metric: metricAddressesCapacity},
	"declined-addresses": {metric: metricAddressesDeclined},

	// Breakdowns of the lifetime counters in exactNames
	// (docs/explanation/metrics.md, "Counters Kea resets on reconfiguration").
	"cumulative-assigned-addresses": {metric: metricAssignmentsBySubnet},
	"reclaimed-leases":              {metric: metricLeasesReclaimedBySubnet},
	"reclaimed-declined-addresses":  {metric: metricDeclinedReclaimedBySubnet},

	// Exported per subnet only: their server-wide keys are the sum, not
	// exported in exactNames.
	"v4-lease-reuses":          {metric: metricLeaseReuses},
	"v4-reservation-conflicts": {metric: metricReservationConflicts},

	// Per-subnet allocation failures: the server-wide ones are exported
	// instead (docs/explanation/metrics.md, "Allocation failures are two
	// metrics").
	"v4-allocation-fail-shared-network": notExported,
	"v4-allocation-fail-subnet":         notExported,
	"v4-allocation-fail-no-pools":       notExported,
	"v4-allocation-fail":                notExported,
	"v4-allocation-fail-classes":        notExported,
}

// packetSuffixes covers the suffix of a `pkt4-<op>-<suffix>` key; the label is
// the operation.
//
// Entries do not use fixedLabels, because classifyPacket does not consult
// it. Add the handling with the entry that needs it.
var packetSuffixes = map[string]mapping{
	"-received": {metric: metricPacketsReceived},
	"-sent":     {metric: metricPacketsSent},
}

// exportedMetrics is every metric an entry of the tables exports a statistic
// as, each once, in order of name.
func exportedMetrics() []*metric {
	var metrics []*metric
	for _, table := range []map[string]mapping{exactNames, subnetSuffixes, packetSuffixes} {
		for _, entry := range table {
			if entry.metric != nil && !slices.Contains(metrics, entry.metric) {
				metrics = append(metrics, entry.metric)
			}
		}
	}
	slices.SortFunc(metrics, func(left, right *metric) int { return strings.Compare(left.name, right.name) })
	return metrics
}

// treatment is what this exporter does with a statistic.
type treatment int

const (
	// treatmentUnmapped is a statistic this exporter has no mapping for. It
	// is the zero value.
	treatmentUnmapped treatment = iota
	// treatmentNotExported is a statistic deliberately not exported.
	treatmentNotExported
	// treatmentExported is a statistic exported as a metric.
	treatmentExported
)

// classification is the treatment of a statistic key, and for an exported
// one, the metric it is exported as and the label values that accompany it,
// nil for an unlabelled metric. Labels are a slice so the arity has one
// source; getting it wrong fails every scrape rather than one series
// (docs/explanation/metrics.md, "Defensive choices").
type classification struct {
	treatment treatment
	metric    *metric
	labels    []string
}

// The classifications of a statistic that is not exported.
var (
	unmappedStatistic    = classification{treatment: treatmentUnmapped}
	notExportedStatistic = classification{treatment: treatmentNotExported}
)

// classify resolves a Kea statistic name to its classification. It never
// returns an error: an unrecognised key is classified unmapped.
func classify(key string) classification {
	if entry, ok := exactNames[key]; ok {
		// Cloned: the table's slice is shared, and an in-place write to the
		// labels, such as an index assignment, would corrupt it process-wide.
		return classificationOf(entry, slices.Clone(entry.fixedLabels))
	}
	if strings.HasPrefix(key, "subnet[") {
		return classifySubnet(key)
	}
	if strings.HasPrefix(key, "pkt4-") {
		return classifyPacket(key)
	}
	return unmappedStatistic
}

// classificationOf is the classification of a statistic whose mapping is
// entry, with labels. A statistic not exported carries no labels.
func classificationOf(entry mapping, labels []string) classification {
	if entry.metric == nil {
		return notExportedStatistic
	}
	return classification{treatment: treatmentExported, metric: entry.metric, labels: labels}
}

// classifySubnet handles `subnet[N].<suffix>`, and recognises then drops
// the `subnet[N].pool[M].<suffix>` form Kea 3.x reports alongside it.
func classifySubnet(key string) classification {
	// A malformed key is unmapped rather than silently skipped: it means Kea
	// emitted a shape this parser does not understand, which is exactly the
	// drift the unmapped path exists to surface (docs/explanation/metrics.md,
	// "Defensive choices"). The ID ends at the first "]", and a "." must follow
	// it.
	subnetID, afterID, closed := strings.Cut(strings.TrimPrefix(key, "subnet["), "]")
	rest, dotted := strings.CutPrefix(afterID, ".")
	if !closed || !dotted {
		return unmappedStatistic
	}

	// Per-pool keys are dropped (docs/explanation/metrics.md, "Totals of other
	// series are not exported"). This also swallows unrecognised per-pool
	// suffixes, the one place notExportedStatistic is broader than a
	// considered omission.
	if strings.HasPrefix(rest, "pool[") {
		return notExportedStatistic
	}
	if entry, ok := subnetSuffixes[rest]; ok {
		// subnetID may be empty for a malformed `subnet[]` key. The label is
		// still emitted, because the metric has one either way.
		return classificationOf(entry, []string{subnetID})
	}
	return unmappedStatistic
}

// classifyPacket handles `pkt4-<op>-received` and `pkt4-<op>-sent`; the
// label is the operation, e.g. "discover" or "lease-query".
func classifyPacket(key string) classification {
	rest := strings.TrimPrefix(key, "pkt4-")
	for suffix, entry := range packetSuffixes {
		if operation, found := strings.CutSuffix(rest, suffix); found {
			return classificationOf(entry, []string{operation})
		}
	}
	return unmappedStatistic
}
