package collecttest

// One scraper run on its own, as a prometheus.Collector, against a stub
// command that returns set arguments.
//
// One reason to change: how one scraper is run without a round.

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/prometheus/client_golang/prometheus"
)

// ScraperCollector is one scraper on its own as a prometheus.Collector,
// scraping Command on every collection and logging to Log, or nowhere while
// Log is nil. Err is what the last scrape returned.
type ScraperCollector struct {
	Scraper collect.Scraper
	Command collect.Command
	Log     *slog.Logger
	Err     error
}

// NewScraperCollector returns a ScraperCollector that runs scraper on its
// own, its command stubbed to return arguments, logging nowhere.
func NewScraperCollector(scraper collect.Scraper, arguments json.RawMessage) *ScraperCollector {
	return &ScraperCollector{Scraper: scraper, Command: StubCommand{Command: scraper.Command(), Arguments: arguments}}
}

// Describe sends the scraper's families.
func (c *ScraperCollector) Describe(out chan<- *prometheus.Desc) { c.Scraper.Describe(out) }

// Collect scrapes with the scraper, logging to Log, and keeps its error.
func (c *ScraperCollector) Collect(out chan<- prometheus.Metric) {
	log := c.Log
	if log == nil {
		log = logtest.QuietLogger
	}
	c.Err = c.Scraper.Scrape(context.Background(), c.Command, out, log)
}
