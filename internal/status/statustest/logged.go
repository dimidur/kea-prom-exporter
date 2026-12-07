// Package statustest reads back from the log the status-get fields the
// exporter could not read.
package statustest

// How the log names a status-get field the exporter could not read.
//
// One reason to change: the line logged for an unread field.

import "github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"

// unhandledMessage is the message logged for a field the exporter could not
// read, the first time it is seen.
const unhandledMessage = "unhandled status field; extend the status-get reading to handle it"

// LoggedUnhandled returns the field named on each line of logs that reports
// one the exporter could not read, in the order logged.
func LoggedUnhandled(logs string) []string {
	return collecttest.AttributeValues(logs, unhandledMessage, "field")
}
