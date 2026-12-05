package stats

// How a subnet Kea no longer configures is recognised, so its assigned gauge
// is left out (docs/explanation/metrics.md, "A removed subnet's assigned
// gauge is left out").
//
// One reason to change: how Kea reports a removed subnet.

import "encoding/json"

// configuredSubnets is the IDs of the subnets Kea is configured with, read
// from the statistics as those with a capacity: Kea reports total-addresses
// only for configured subnets.
func configuredSubnets(stats map[string]json.RawMessage) map[string]struct{} {
	configured := map[string]struct{}{}
	for key := range stats {
		if stat := classify(key); stat.metric == metricAddressesCapacity {
			configured[stat.labels[0]] = struct{}{}
		}
	}
	return configured
}

// isRemovedSubnetGauge reports whether stat is the assigned-addresses gauge
// of a subnet missing from configured, which is left out.
func isRemovedSubnetGauge(stat class, configured map[string]struct{}) bool {
	if stat.metric != metricAddressesAssigned {
		return false
	}
	_, ok := configured[stat.labels[0]]
	return !ok
}
