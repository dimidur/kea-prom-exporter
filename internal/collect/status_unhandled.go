package collect

// How a field of status-get that cannot be read is reported: the name it is
// noted under, a nested field's path included, and how it is counted and
// logged.
//
// One reason to change: how a field that cannot be read is reported.

import "log/slog"

// fieldPath is key's dotted path within field: field.key.
func fieldPath(field, key string) string { return field + "." + key }

// pathNoter is a noter that notes each key to noter under its path within
// field.
type pathNoter struct {
	field string
	noter noter
}

// Note notes key to the noter under its path within the field.
func (n pathNoter) Note(key string) { n.noter.Note(fieldPath(n.field, key)) }

// newUnhandledStatusFields returns a count of the fields that cannot be
// read, none seen yet.
func newUnhandledStatusFields() *unhandledKeys {
	return newUnhandledKeys(unhandledStatusFields)
}

// unhandledStatusFieldNoter returns the noter that adds a field that cannot
// be read to unhandled, logging it to log the first time.
func unhandledStatusFieldNoter(unhandled unhandledCounter, log *slog.Logger) loggingNoter {
	return loggingNoter{counter: unhandled, log: log,
		message: "unhandled status field; extend the status-get reading to handle it", attribute: "field"}
}
