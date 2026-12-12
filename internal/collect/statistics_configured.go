package collect

// How a subnet Kea no longer configures is recognised
// (docs/explanation/metrics.md, "A removed subnet's assigned gauge is left
// out").
//
// One reason to change: how Kea reports a removed subnet.

import "encoding/json"

// configuredSubnets is the IDs of the subnets Kea is configured with, read
// from the statistics as those with a capacity: Kea reports total-addresses
// only for configured subnets.
func configuredSubnets(stats map[string]json.RawMessage) map[string]struct{} {
	configured := map[string]struct{}{}
	for key := range stats {
		if classified := classifyStatistic(key); classified.metric == metricAddressesCapacity {
			configured[classified.labels[0]] = struct{}{}
		}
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
