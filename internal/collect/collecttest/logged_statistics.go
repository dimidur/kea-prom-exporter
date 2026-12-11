package collecttest

// How the log names a statistic the exporter could not read.
//
// One reason to change: the record logged for an unread statistic.

import "github.com/dimidur/kea-prom-exporter/internal/logtest"

// unhandledStatisticMessage is the message logged for a statistic the
// exporter could not read, the first time it is seen.
const unhandledStatisticMessage = "unhandled statistic; extend the statistics mapping to handle it"

// LoggedUnhandledStatistics returns the statistic named by each record that
// reports one the exporter could not read, in the order logged.
func LoggedUnhandledStatistics(records *logtest.Records) []string {
	return records.Values(unhandledStatisticMessage, "statistic")
}
