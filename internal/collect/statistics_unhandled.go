package collect

// How a statistic that cannot be read is reported: the gauge it is counted
// in, and the record it is logged with.
//
// One reason to change: how a statistic that cannot be read is reported.

import "github.com/prometheus/client_golang/prometheus"

// unhandledStatistics is the kind of key a statistic that cannot be read is:
// one with no mapping, or whose value is not a number.
var unhandledStatistics = unhandledKind{
	gauge: prometheus.NewDesc(ExporterNamespace+"_unhandled_statistics",
		"Number of distinct Kea statistics seen that this exporter has no mapping for, or whose value is not a number.", nil, nil),
	message:   "unhandled statistic; extend the statistics mapping to handle it",
	attribute: "statistic",
}
