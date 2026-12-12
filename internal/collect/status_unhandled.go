package collect

// How a field of status-get that cannot be read is reported: the gauge it is
// counted in, and the record it is logged with.
//
// One reason to change: how a field that cannot be read is reported.

import "github.com/prometheus/client_golang/prometheus"

// unhandledStatusFields is the kind of key a field of status-get that cannot
// be read is, or a state in one that is not known.
var unhandledStatusFields = unhandledKind{
	gauge: prometheus.NewDesc(ExporterNamespace+"_unhandled_status_fields",
		"Number of distinct fields of Kea's status-get reply, or states in them, seen that this exporter cannot read: a state it does not know, or a value of the wrong type or shape.",
		nil, nil),
	message:   "unhandled status field; extend the status-get reading to handle it",
	attribute: "field",
}
