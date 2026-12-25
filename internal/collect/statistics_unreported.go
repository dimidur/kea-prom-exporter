package collect

// Which per-subnet statistics Kea has not reported for a configured subnet,
// and so are exported at 0.
//
// One reason to change: how a statistic Kea reports only from a subnet's
// first count is found missing.

import "encoding/json"

// unreportedZeros returns the keys of the statistics stats lacks that
// subnetSuffixes zeroes until reported, for each subnet in configured: one
// key per subnet and suffix, in no order. A key stats holds is never among
// them, whatever its value, so Kea's own value, or its having none, wins.
func unreportedZeros(stats map[string]json.RawMessage, configured map[string]struct{}) []string {
	var keys []string
	for subnetID := range configured {
		for suffix, entry := range subnetSuffixes {
			key := subnetStatisticKey(subnetID, suffix)
			if _, reported := stats[key]; entry.zeroUntilReported && !reported {
				keys = append(keys, key)
			}
		}
	}
	return keys
}
