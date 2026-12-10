package stats

// How a Kea statistic name is read: which form it takes, and so its
// classification, from the table that form is looked up in.
//
// One reason to change: the forms Kea writes statistic names in (`name`,
// `subnet[N].<suffix>`, `subnet[N].pool[M].<suffix>`,
// `pkt4-<op><suffix>`). What each name is exported as lives in mapping.go,
// except the per-pool form, which this file drops whole.

import (
	"slices"
	"strings"
)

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
		return classificationOf(entry.metric, slices.Clone(entry.fixedLabels))
	}
	if strings.HasPrefix(key, "subnet[") {
		return classifySubnet(key)
	}
	if strings.HasPrefix(key, "pkt4-") {
		return classifyPacket(key)
	}
	return unmappedStatistic
}

// classificationOf is the classification of a statistic whose metric is
// target, with labels; a nil target is a statistic deliberately not
// exported, which carries no labels.
func classificationOf(target *metric, labels []string) classification {
	if target == nil {
		return notExportedStatistic
	}
	return classification{treatment: treatmentExported, metric: target, labels: labels}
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
	if target, ok := subnetSuffixes[rest]; ok {
		// subnetID may be empty for a malformed `subnet[]` key. The label is
		// still emitted, because the metric has one either way.
		return classificationOf(target, []string{subnetID})
	}
	return unmappedStatistic
}

// classifyPacket handles `pkt4-<op><suffix>` for each suffix of
// packetSuffixes; the label is the operation, e.g. "discover" or
// "lease-query".
func classifyPacket(key string) classification {
	rest := strings.TrimPrefix(key, "pkt4-")
	for suffix, target := range packetSuffixes {
		if operation, found := strings.CutSuffix(rest, suffix); found {
			return classificationOf(target, []string{operation})
		}
	}
	return unmappedStatistic
}
