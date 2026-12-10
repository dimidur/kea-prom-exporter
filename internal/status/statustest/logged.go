// Package statustest reads back from the log the status-get fields the
// exporter could not read.
package statustest

// How the log names a status-get field the exporter could not read.
//
// One reason to change: the record logged for an unread field.

import "github.com/dimidur/kea-prom-exporter/internal/logtest"

// unhandledMessage is the message logged for a field the exporter could not
// read, the first time it is seen.
const unhandledMessage = "unhandled status field; extend the status-get reading to handle it"

// LoggedUnhandled returns the field named by each record that reports one
// the exporter could not read, in the order logged.
func LoggedUnhandled(records *logtest.Records) []string {
	return records.Values(unhandledMessage, "field")
}
