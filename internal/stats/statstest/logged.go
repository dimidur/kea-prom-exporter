package statstest

// How the log names a statistic the exporter could not read.
//
// One reason to change: the line logged for an unread statistic.

import "github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"

// unhandledMessage is the message logged for a statistic the exporter could
// not read, the first time it is seen.
const unhandledMessage = "unhandled statistic; extend the statistics mapping to handle it"

// LoggedUnhandled returns the statistic named on each line of logs that
// reports one the exporter could not read, in the order logged.
func LoggedUnhandled(logs string) []string {
	return collecttest.AttributeValues(logs, unhandledMessage, "statistic")
}
