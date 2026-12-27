package collect

// How a subnet Kea no longer configures, and a pool-id no pool of a subnet
// has, are recognised (docs/explanation/metrics.md, "A removed subnet's
// assigned gauge is left out" and "A pool-id with no pools has no gauges").
//
// One reason to change: how Kea reports what it is not configured with.

import (
	"encoding/json"
	"iter"
)

// classifiedLabels yields the labels of each statistic of stats classified
// as metric.
func classifiedLabels(stats map[string]json.RawMessage, metric *statisticMetric) iter.Seq[[]string] {
	return func(yield func([]string) bool) {
		for key := range stats {
			if classified := classifyStatistic(key); classified.metric == metric && !yield(classified.labels) {
				return
			}
		}
	}
}

// configuredSubnets is the IDs of the subnets Kea is configured with, read
// from the statistics as those with a capacity: Kea reports total-addresses
// only for configured subnets.
func configuredSubnets(stats map[string]json.RawMessage) map[string]struct{} {
	configured := map[string]struct{}{}
	for labels := range classifiedLabels(stats, metricAddressesCapacity) {
		configured[labels[0]] = struct{}{}
	}
	return configured
}

// isRemovedSubnetGauge reports whether classified is the assigned-addresses
// gauge of a subnet missing from configured.
func isRemovedSubnetGauge(classified statisticClassification, configured map[string]struct{}) bool {
	if classified.metric != metricAddressesAssigned {
		return false
	}
	_, ok := configured[classified.labels[0]]
	return !ok
}

// poolID names the pools of one pool-id of a subnet: the subnet ID and the
// pool-id, as Kea writes them.
type poolID struct {
	subnet, pool string
}

// configuredPools is the pools Kea is configured with, read from the
// statistics as those with a capacity: Kea reports total-addresses only for
// a pool-id some pool of the subnet has.
func configuredPools(stats map[string]json.RawMessage) map[poolID]struct{} {
	configured := map[poolID]struct{}{}
	for labels := range classifiedLabels(stats, metricAddressesCapacityByPool) {
		configured[poolID{subnet: labels[0], pool: labels[1]}] = struct{}{}
	}
	return configured
}

// isPoolGaugeWithoutCapacity reports whether classified is the assigned or
// declined gauge of a pool missing from configured: a pool-id no pool has,
// which Kea counts leases under when it counts them again by the pool-id
// each holds.
func isPoolGaugeWithoutCapacity(classified statisticClassification, configured map[poolID]struct{}) bool {
	if classified.metric != metricAddressesAssignedByPool && classified.metric != metricAddressesDeclinedByPool {
		return false
	}
	_, ok := configured[poolID{subnet: classified.labels[0], pool: classified.labels[1]}]
	return !ok
}
