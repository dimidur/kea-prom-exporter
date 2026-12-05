package stats

// Mapping from the statistic names Kea reports onto this exporter's metrics.
//
// One reason to change: Kea renamed, added, or removed a statistic.
// The metric each statistic is exported as lives in metrics.go, which
// changes for a different reason: what the exporter calls that metric and
// how it describes it.
//
// Why a given statistic is exported, ignored, or split across two metrics is
// in docs/explanation/metrics.md. The comments below say only what is needed to
// edit a row correctly.

import (
	"slices"
	"strings"
)

// row is a table entry: the metric a statistic feeds, plus any label
// values the key itself does not supply. A nil metric is a statistic
// deliberately not exported, which is distinct from one with no row, so a
// considered omission is not reported as a gap.
//
// Only exactNames uses `extra`; the other tables derive their single label
// from the key. It exists because several Kea statistics differ only in their
// name and belong on one metric under different labels:
// v4-allocation-fail-no-pools is the "no-pools" cause of the same counter
// that v4-allocation-fail is the "attempts-exhausted" cause of.
type row struct {
	metric *metric
	extra  []string
}

// ignoredRow is the row of a statistic deliberately not exported.
var ignoredRow = row{}

// exactNames covers statistics Kea reports under a fixed name.
//
// A statistic for a metric that exists already is one row here. A new metric
// is also a variable in metrics.go for the row to point at.
var exactNames = map[string]row{
	// Grand totals, and totals of the per-subnet series exported instead
	// (docs/explanation/metrics.md, "Totals of other series are not exported").
	"pkt4-received":            ignoredRow,
	"pkt4-sent":                ignoredRow,
	"assigned-addresses":       ignoredRow,
	"declined-addresses":       ignoredRow,
	"v4-lease-reuses":          ignoredRow,
	"v4-reservation-conflicts": ignoredRow,

	// Lifetime counters, exported beside their per-subnet breakdowns because
	// a configuration change resets only the per-subnet ones
	// (docs/explanation/metrics.md, "Counters Kea resets on reconfiguration").
	"cumulative-assigned-addresses": {metric: metricAssignments},
	"reclaimed-leases":              {metric: metricLeasesReclaimed},
	"reclaimed-declined-addresses":  {metric: metricDeclinedReclaimed},

	// Exported from the server-wide keys, where the address gauges come from
	// the per-subnet ones, and as two metrics rather than one labelled metric
	// (docs/explanation/metrics.md, "Allocation failures are two metrics").
	"v4-allocation-fail-shared-network": {metric: metricAllocFailByScope, extra: []string{"shared-network"}},
	"v4-allocation-fail-subnet":         {metric: metricAllocFailByScope, extra: []string{"subnet"}},
	"v4-allocation-fail-no-pools":       {metric: metricAllocFailByCause, extra: []string{"no-pools"}},
	"v4-allocation-fail":                {metric: metricAllocFailByCause, extra: []string{"attempts-exhausted"}},

	// Counts the same failures as the by-cause metric
	// (docs/explanation/metrics.md, "Allocation failures are two metrics").
	"v4-allocation-fail-classes": ignoredRow,

	// The total, and below it the reasons that sum to it, as their own metric
	// rather than a label on the total (docs/explanation/metrics.md, "Drop
	// reasons and the drop total").
	"pkt4-receive-drop": {metric: metricPacketsDropped},

	"pkt4-queue-full":        {metric: metricDropReason, extra: []string{"queue-full"}},
	"pkt4-parse-failed":      {metric: metricDropReason, extra: []string{"parse-failed"}},
	"pkt4-processing-failed": {metric: metricDropReason, extra: []string{"processing-failed"}},
	"pkt4-service-disabled":  {metric: metricDropReason, extra: []string{"service-disabled"}},
	"pkt4-admin-filtered":    {metric: metricDropReason, extra: []string{"admin-filtered"}},
	"pkt4-limit-exceeded":    {metric: metricDropReason, extra: []string{"limit-exceeded"}},
	"pkt4-rfc-violation":     {metric: metricDropReason, extra: []string{"rfc-violation"}},
	"pkt4-not-for-us":        {metric: metricDropReason, extra: []string{"not-for-us"}},
	"pkt4-duplicate":         {metric: metricDropReason, extra: []string{"duplicate"}},
}

// subnetSuffixes covers the suffix of a `subnet[N].<suffix>` key. The subnet ID
// is the only label; rows do not use `extra` and classifySubnet does not
// consult it, which a test enforces.
//
// Allocation failures are handled on the global keys instead; see exactNames.
var subnetSuffixes = map[string]row{
	"assigned-addresses": {metric: metricAddressesAssigned},
	"total-addresses":    {metric: metricAddressesCapacity},
	"declined-addresses": {metric: metricAddressesDeclined},

	// Breakdowns of the lifetime counters in exactNames
	// (docs/explanation/metrics.md, "Counters Kea resets on reconfiguration").
	"cumulative-assigned-addresses": {metric: metricAssignmentsBySubnet},
	"reclaimed-leases":              {metric: metricLeasesReclaimedBySubnet},
	"reclaimed-declined-addresses":  {metric: metricDeclinedReclaimedBySubnet},

	// Exported per subnet only: their server-wide keys are the sum, ignored in
	// exactNames.
	"v4-lease-reuses":          {metric: metricLeaseReuses},
	"v4-reservation-conflicts": {metric: metricReservationConflicts},

	// Per-subnet allocation failures: the server-wide ones are exported
	// instead (docs/explanation/metrics.md, "Allocation failures are two
	// metrics").
	"v4-allocation-fail-shared-network": ignoredRow,
	"v4-allocation-fail-subnet":         ignoredRow,
	"v4-allocation-fail-no-pools":       ignoredRow,
	"v4-allocation-fail":                ignoredRow,
	"v4-allocation-fail-classes":        ignoredRow,
}

// packetSuffixes covers the suffix of a `pkt4-<op>-<suffix>` key; the label is
// the operation. A table rather than a switch so the tests can derive the
// mapped set instead of restating it.
//
// Rows do not use `extra`, because classifyPacket does not consult it.
// Add the handling with the row that needs it.
var packetSuffixes = map[string]row{
	"-received": {metric: metricPacketsReceived},
	"-sent":     {metric: metricPacketsSent},
}

// exportedMetrics is every metric a row of the tables exports a statistic
// as, each once, in order of name: the metric families the part describes.
func exportedMetrics() []*metric {
	var metrics []*metric
	for _, table := range []map[string]row{exactNames, subnetSuffixes, packetSuffixes} {
		for _, entry := range table {
			if entry.metric != nil && !slices.Contains(metrics, entry.metric) {
				metrics = append(metrics, entry.metric)
			}
		}
	}
	slices.SortFunc(metrics, func(left, right *metric) int { return strings.Compare(left.name, right.name) })
	return metrics
}

// kind is what a statistic key means to this exporter.
type kind int

const (
	// kindUnmapped is a statistic this exporter has no row for: logged once
	// and counted, never silently dropped. It is the zero value.
	kindUnmapped kind = iota
	// kindIgnored is a statistic deliberately not exported.
	kindIgnored
	// kindExported is a statistic exported as a metric.
	kindExported
)

// class is what a statistic key means, and for an exported one, the
// metric it is exported as and the label values that accompany it, nil for
// an unlabelled metric. Labels are a slice so the arity has one source;
// getting it wrong fails every scrape rather than one series
// (docs/explanation/metrics.md, "Defensive choices").
type class struct {
	kind   kind
	metric *metric
	labels []string
}

// The classes of a statistic that is not exported.
var (
	unmapped = class{kind: kindUnmapped}
	ignored  = class{kind: kindIgnored}
)

// classify resolves a Kea statistic name to what it means. It never
// returns an error: an unrecognised key is unmapped, which the caller logs
// once and counts.
func classify(key string) class {
	if entry, ok := exactNames[key]; ok {
		// Cloned: the table's slice is shared, and an in-place write at a call
		// site, such as an index assignment, would corrupt it process-wide.
		return classOf(entry, slices.Clone(entry.extra))
	}
	if strings.HasPrefix(key, "subnet[") {
		return classifySubnet(key)
	}
	if strings.HasPrefix(key, "pkt4-") {
		return classifyPacket(key)
	}
	return unmapped
}

// classOf is the class of a statistic whose row is entry, with labels. An
// ignored statistic carries no labels; otherwise a caller could read a label
// set for something never emitted.
func classOf(entry row, labels []string) class {
	if entry.metric == nil {
		return ignored
	}
	return class{kind: kindExported, metric: entry.metric, labels: labels}
}

// classifySubnet handles `subnet[N].<suffix>`, and recognises then drops
// the `subnet[N].pool[M].<suffix>` form Kea 3.x reports alongside it.
func classifySubnet(key string) class {
	// A malformed key is unmapped rather than silently skipped: it means Kea
	// emitted a shape this parser does not understand, which is exactly the
	// drift the unmapped path exists to surface (docs/explanation/metrics.md,
	// "Defensive choices"). The ID ends at the first "]", and a "." must follow
	// it.
	subnetID, afterID, closed := strings.Cut(strings.TrimPrefix(key, "subnet["), "]")
	rest, dotted := strings.CutPrefix(afterID, ".")
	if !closed || !dotted {
		return unmapped
	}

	// Per-pool keys are dropped (docs/explanation/metrics.md, "Totals of other
	// series are not exported"). This also swallows unrecognised per-pool
	// suffixes, the one place ignored is broader than a considered omission.
	if strings.HasPrefix(rest, "pool[") {
		return ignored
	}
	if entry, ok := subnetSuffixes[rest]; ok {
		// subnetID may be empty for a malformed `subnet[]` key. The label is
		// still emitted, because the metric has one either way.
		return classOf(entry, []string{subnetID})
	}
	return unmapped
}

// classifyPacket handles `pkt4-<op>-received` and `pkt4-<op>-sent`; the
// label is the operation, e.g. "discover" or "lease-query".
func classifyPacket(key string) class {
	rest := strings.TrimPrefix(key, "pkt4-")
	for suffix, entry := range packetSuffixes {
		if operation, found := strings.CutSuffix(rest, suffix); found {
			return classOf(entry, []string{operation})
		}
	}
	return unmapped
}
