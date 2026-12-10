package statstest

// How the log names a statistic the exporter could not read.
//
// One reason to change: the record logged for an unread statistic.

import "github.com/dimidur/kea-prom-exporter/internal/logtest"

// unhandledMessage is the message logged for a statistic the exporter could
// not read, the first time it is seen.
const unhandledMessage = "unhandled statistic; extend the statistics mapping to handle it"

// LoggedUnhandled returns the statistic named by each record that reports
// one the exporter could not read, in the order logged.
func LoggedUnhandled(records *logtest.Records) []string {
	return records.Values(unhandledMessage, "statistic")
}
