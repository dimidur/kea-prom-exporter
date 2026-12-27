package collect

// How a subnet whose pools Kea has counted again is told apart
// (docs/explanation/metrics.md, "Per-pool gauges Kea counts again").
//
// One reason to change: how a subnet whose pools Kea has counted again is
// told apart.

import "encoding/json"

// capacity is one total-addresses as a reply of statistic-get-all reports
// it, and whether Kea reports a number for it.
type capacity struct {
	value float64
	read  bool
}

// plus is c and other added, read only when both are.
func (c capacity) plus(other capacity) capacity {
	return capacity{value: c.value + other.value, read: c.read && other.read}
}

// poolBalance is one subnet's capacity as a reply of statistic-get-all
// reports it: the subnet's own total-addresses, the sum of its pools', and
// whether Kea reports a number for each of them.
type poolBalance struct {
	subnet, pools float64
	read          bool
}

// balanced reports whether the subnet's capacities were read and its pools
// add up to its own.
func (b poolBalance) balanced() bool { return b.read && b.subnet == b.pools }

// unbalancedSubnets returns, by subnet ID, the capacities of each subnet
// whose pools' total-addresses in stats do not add up to its own, or cannot
// be read: Kea counts every existing pool's capacity again on each
// subnet4-add or network4-add, until a recount puts it right.
func unbalancedSubnets(stats map[string]json.RawMessage) map[string]poolBalance {
	subnets := map[string]capacity{}
	for labels, samples := range classifiedStatistics(stats, metricAddressesCapacity) {
		subnets[labels[0]] = capacityOf(samples)
	}
	pools := map[string]capacity{}
	for labels, samples := range classifiedStatistics(stats, metricAddressesCapacityByPool) {
		if sum, seen := pools[labels[0]]; seen {
			pools[labels[0]] = sum.plus(capacityOf(samples))
		} else {
			pools[labels[0]] = capacityOf(samples)
		}
	}
	unbalanced := map[string]poolBalance{}
	for id, poolsCapacity := range pools {
		subnetCapacity := subnets[id]
		balance := poolBalance{subnet: subnetCapacity.value, pools: poolsCapacity.value, read: subnetCapacity.read && poolsCapacity.read}
		if !balance.balanced() {
			unbalanced[id] = balance
		}
	}
	return unbalanced
}

// capacityOf is the capacity samples hold: their newest value, read when Kea
// reports a number.
func capacityOf(samples json.RawMessage) capacity {
	value, held := newestSample(samples)
	return capacity{value: value, read: held == sampleNumber}
}

// isUnbalancedPoolGauge reports whether classified is the capacity or
// assigned gauge of a pool of a subnet in unbalanced, the two Kea counts
// again.
func isUnbalancedPoolGauge(classified statisticClassification, unbalanced map[string]poolBalance) bool {
	if classified.metric != metricAddressesCapacityByPool && classified.metric != metricAddressesAssignedByPool {
		return false
	}
	_, ok := unbalanced[classified.labels[0]]
	return ok
}
