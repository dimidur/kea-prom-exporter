package collect

// How a Kea statistic name is read: which form it takes, and so its
// classification, from the table that form is looked up in.
//
// One reason to change: the forms Kea writes statistic names in (`name`,
// `subnet[N].<suffix>`, `subnet[N].pool[P].<suffix>`,
// `pkt4-<op><suffix>`). What each name is exported as lives in
// statistics_mapping.go.

import (
	"encoding/json"
	"iter"
	"strings"
)

// statisticTreatment is what this exporter does with a statistic.
type statisticTreatment int

const (
	// statisticTreatmentUnmapped is a statistic this exporter has no mapping
	// for. It is the zero value.
	statisticTreatmentUnmapped statisticTreatment = iota
	// statisticTreatmentNotExported is a statistic deliberately not exported.
	statisticTreatmentNotExported
	// statisticTreatmentExported is a statistic exported as a metric.
	statisticTreatmentExported
)

// statisticClassification is the treatment of a statistic key, and for an
// exported one, the metric it is exported as and the label values that
// accompany it, nil for an unlabelled metric. Labels are a slice so the arity
// has one source; getting it wrong fails every scrape rather than one series
// (docs/explanation/metrics.md, "Defensive choices").
type statisticClassification struct {
	treatment statisticTreatment
	metric    *statisticMetric
	labels    []string
}

// The classifications of a statistic that is not exported.
var (
	unmappedStatistic    = statisticClassification{treatment: statisticTreatmentUnmapped}
	notExportedStatistic = statisticClassification{treatment: statisticTreatmentNotExported}
)

// classifyStatistic resolves a Kea statistic name to its classification. It
// never returns an error: an unrecognised key is classified unmapped.
func classifyStatistic(key string) statisticClassification {
	if entry, ok := exactStatisticNames[key]; ok {
		return entry.classifiedWith()
	}
	if strings.HasPrefix(key, "subnet[") {
		return classifySubnetStatistic(key)
	}
	if strings.HasPrefix(key, "pkt4-") {
		return classifyPacketStatistic(key)
	}
	return unmappedStatistic
}

// classifiedStatistics yields the labels and the samples of each statistic of
// stats classified as metric.
func classifiedStatistics(stats map[string]json.RawMessage, metric *statisticMetric) iter.Seq2[[]string, json.RawMessage] {
	return func(yield func([]string, json.RawMessage) bool) {
		for key, samples := range stats {
			if classified := classifyStatistic(key); classified.metric == metric && !yield(classified.labels, samples) {
				return
			}
		}
	}
}

// statisticClassificationOf is the classification of a statistic whose
// metric is target, with labels; a nil target is a statistic deliberately not
// exported, which carries no labels.
func statisticClassificationOf(target *statisticMetric, labels []string) statisticClassification {
	if target == nil {
		return notExportedStatistic
	}
	return statisticClassification{treatment: statisticTreatmentExported, metric: target, labels: labels}
}

// classifiedWith is the classification of a statistic mapping maps, labelled
// with leading and then the mapping's fixed labels. The labels are a new
// slice, never the table's: the table is shared, and an in-place write to
// them, such as an index assignment, would corrupt it process-wide.
func (mapping statisticMapping) classifiedWith(leading ...string) statisticClassification {
	return statisticClassificationOf(mapping.metric, append(leading, mapping.fixedLabels...))
}

// classifySubnetStatistic handles `subnet[N].<suffix>`, and the
// `subnet[N].pool[P].<suffix>` form Kea 3.x reports alongside it.
func classifySubnetStatistic(key string) statisticClassification {
	// A malformed key is unmapped rather than skipped: it is a shape Kea did
	// not write before, so it is counted (docs/explanation/metrics.md,
	// "Statistics the exporter cannot export"), and a malformed subnet key
	// read as the statistic it resembles would duplicate that statistic's
	// series ("Defensive choices").
	subnetID, rest, ok := cutIndexed(key, "subnet[")
	if !ok {
		return unmappedStatistic
	}
	if poolID, suffix, isPool := cutIndexed(rest, "pool["); isPool {
		return classifyPoolStatistic(subnetID, poolID, suffix)
	}
	if entry, ok := subnetSuffixes[rest]; ok {
		// subnetID may be empty for a malformed `subnet[]` key. The label is
		// still emitted, because the metric has one either way.
		return entry.classifiedWith(subnetID)
	}
	return unmappedStatistic
}

// classifyPoolStatistic handles the statistic suffix of the pools of
// pool-id poolID in the subnet with the ID subnetID; one poolSuffixes does
// not cover is unmapped.
func classifyPoolStatistic(subnetID, poolID, suffix string) statisticClassification {
	if entry, ok := poolSuffixes[suffix]; ok {
		return entry.classifiedWith(subnetID, poolID)
	}
	return unmappedStatistic
}

// cutIndexed returns the index and the rest of key, a statistic name made of
// prefix, such as "subnet[", an index closed by "]", a "." and the rest, and
// whether key is one. The index ends at the first "]", and may be empty.
func cutIndexed(key, prefix string) (index, rest string, ok bool) {
	afterPrefix, prefixed := strings.CutPrefix(key, prefix)
	index, afterIndex, closed := strings.Cut(afterPrefix, "]")
	rest, dotted := strings.CutPrefix(afterIndex, ".")
	return index, rest, prefixed && closed && dotted
}

// subnetStatisticKey is the `subnet[N].<suffix>` key Kea reports the
// statistic suffix of the subnet with the ID subnetID under, the form
// classifySubnetStatistic reads.
func subnetStatisticKey(subnetID, suffix string) string {
	return "subnet[" + subnetID + "]." + suffix
}

// classifyPacketStatistic handles `pkt4-<op><suffix>` for each suffix of
// packetSuffixes; the label is the operation, e.g. "discover" or
// "lease-query".
func classifyPacketStatistic(key string) statisticClassification {
	rest := strings.TrimPrefix(key, "pkt4-")
	for suffix, target := range packetSuffixes {
		if operation, found := strings.CutSuffix(rest, suffix); found {
			return statisticClassificationOf(target, []string{operation})
		}
	}
	return unmappedStatistic
}
