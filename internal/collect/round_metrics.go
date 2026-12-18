package collect

// The families a scrape round reports about itself.
//
// One reason to change: what a scrape round calls the families it reports
// about itself, or how it describes them.

import "github.com/prometheus/client_golang/prometheus"

// Whether the scrape and each command succeeded, and how long the scrape
// took.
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
