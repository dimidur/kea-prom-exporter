package scrape

// The metric families the exporter reports about its own work.
//
// One reason to change: what the exporter calls its own metrics, or how it
// describes them.

import "github.com/prometheus/client_golang/prometheus"

// ExporterNamespace prefixes every metric family that describes the exporter
// itself rather than Kea or one scrape of it.
const ExporterNamespace = "kea_exporter"

// Whether the scrape and each command succeeded, and how long the scrape
// took. The duration is standard for an exporter: it is what tells you the
// exporter rather than Kea is the slow part.
var (
	up = prometheus.NewDesc("kea_up",
		"1 if the last scrape of the Kea control socket succeeded, else 0.", nil, nil)
	commandUp = prometheus.NewDesc("kea_command_up",
		"1 if this Kea control command succeeded on the last scrape, else 0.", []string{"command"}, nil)
	scrapeErrors = prometheus.NewDesc("kea_scrape_errors_total",
		"Cumulative scrape errors since exporter start, by command.", []string{"command"}, nil)
	scrapeDuration = prometheus.NewDesc("kea_scrape_duration_seconds",
		"Duration of the exporter's collection for this scrape, including the Kea round trips.", nil, nil)
)
