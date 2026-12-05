// Package statstest is what tests outside the statistics mapping need to
// know of its gaps: the statistics a stock Kea reports that it does not map,
// and how a scrape reports one it could not read. Only tests import it.
package statstest

// The statistics mapping's gaps, as a test sees them.
//
// One reason to change: a statistic is mapped, or left unmapped, or the way
// an unread one is reported changes.

import (
	"regexp"

	"github.com/dimidur/kea-prom-exporter/internal/scrape/scrapetest"
)

// UnmappedStatistics are the statistics a stock Kea reports that the exporter
// does not map yet, with the subnet index written as [N]: none, on the
// supported Kea with no hook that reports statistics of its own. A statistic
// in neither this list nor the mapping tables is one a Kea release added.
var UnmappedStatistics = []string{}

// statisticIndex matches the index in a statistic name such as subnet[1].
var statisticIndex = regexp.MustCompile(`\[[0-9]+\]`)

// UnmappedForm is key as UnmappedStatistics writes it, with [N] for each
// index.
func UnmappedForm(key string) string {
	return statisticIndex.ReplaceAllString(key, "[N]")
}

// LoggedUnhandled is the statistic each line of logs names as one a scrape
// could not read, in the order logged.
func LoggedUnhandled(logs string) []string {
	return scrapetest.LoggedKeys(logs, "unhandled statistic", "statistic")
}
