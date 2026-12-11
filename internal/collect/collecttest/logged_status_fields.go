package collecttest

// How the log names a status-get field the exporter could not read.
//
// One reason to change: the record logged for an unread field.

import "github.com/dimidur/kea-prom-exporter/internal/logtest"

// unhandledStatusFieldMessage is the message logged for a field the exporter
// could not read, the first time it is seen.
const unhandledStatusFieldMessage = "unhandled status field; extend the status-get reading to handle it"

// LoggedUnhandledStatusFields returns the field named by each record that
// reports one the exporter could not read, in the order logged.
func LoggedUnhandledStatusFields(records *logtest.Records) []string {
	return records.Values(unhandledStatusFieldMessage, "field")
}
