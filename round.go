package main

// Which scrapers make up a scrape round, and in what order.
//
// One reason to change: a scraper is added to, dropped from, or replaced in
// the round.

import (
	"log/slog"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/stats"
	"github.com/dimidur/kea-prom-exporter/internal/status"
)

// scraperConstructors holds a constructor for each scraper of a round, in
// the order their commands are sent; each scraper logs to log, and one that
// reports times reads the scrape time from now. Its length is the number of
// commands a scrape sends.
var scraperConstructors = []func(log *slog.Logger, now func() time.Time) collect.Scraper{
	func(log *slog.Logger, _ func() time.Time) collect.Scraper { return stats.NewScraper(log) },
	func(log *slog.Logger, now func() time.Time) collect.Scraper { return status.NewScraper(log, now) },
}

// newCollector returns the collector that scrapes caller with every scraper
// of scraperConstructors, logging to log and reading the time from now.
func newCollector(caller collect.Caller, log *slog.Logger, now func() time.Time) *collect.Collector {
	scrapers := make([]collect.Scraper, 0, len(scraperConstructors))
	for _, newScraper := range scraperConstructors {
		scrapers = append(scrapers, newScraper(log, now))
	}
	return collect.New(caller, scrapers, log, now)
}
