// Package statstest holds the statistics mapping's known gaps, the
// statistics a stock Kea reports that it does not map, and reads back from
// the log the statistics the exporter could not read.
package statstest

// The statistics mapping's known gaps.
//
// One reason to change: a statistic is mapped, or left unmapped.

import "regexp"

// UnmappedStatistics are the statistics a stock Kea reports that the exporter
// does not map yet, with the subnet index written as [N]: none, on the
// supported Kea with no hook that reports statistics of its own. A statistic
// in neither this list nor the mapping tables is one a Kea release added.
var UnmappedStatistics = []string{}

// statisticIndex matches the index in a statistic name such as subnet[1].
var statisticIndex = regexp.MustCompile(`\[[0-9]+\]`)

// MaskIndexes is key with each index written as [N], as UnmappedStatistics
// writes them.
func MaskIndexes(key string) string {
	return statisticIndex.ReplaceAllString(key, "[N]")
}
