package status

// How a field of status-get that cannot be read is reported: the name it is
// noted under, and how it is counted and logged.
//
// One reason to change: how a field that cannot be read is reported.

import (
	"log/slog"

	"github.com/dimidur/kea-prom-exporter/internal/scrape"
)

// noter notes a field that cannot be read, or a state in one that is not
// known, under its name.
type noter interface{ Note(key string) }

// path is key's dotted path within field: field.key.
func path(field, key string) string { return field + "." + key }

// newUnhandled returns a count of the fields that cannot be read, each logged
// to log the first time it is noted.
func newUnhandled(log *slog.Logger) *scrape.UnhandledKeys {
	return &scrape.UnhandledKeys{
		Gauge:     unhandledFields,
		Log:       log,
		Message:   "unhandled status field; extend the status-get reading to handle it",
		Attribute: "field",
	}
}
