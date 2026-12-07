package collecttest

// One scraper run on its own, as a prometheus.Collector, against a stub
// command that returns set arguments.
//
// One reason to change: how one scraper is run without a round.

import (
	"context"
	"encoding/json"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/control"
	"github.com/dimidur/kea-prom-exporter/internal/control/controltest"
	"github.com/prometheus/client_golang/prometheus"
)

// ScraperCollector is one scraper on its own as a prometheus.Collector,
// scraping Command on every collection. Err is what the last scrape
// returned.
type ScraperCollector struct {
	Scraper collect.Scraper
	Command control.Command
	Err     error
}

// NewScraperCollector returns a ScraperCollector that runs scraper on its
// own, its command stubbed to return arguments.
func NewScraperCollector(scraper collect.Scraper, arguments json.RawMessage) *ScraperCollector {
	return &ScraperCollector{Scraper: scraper, Command: controltest.StubCommand{Command: scraper.Command(), Arguments: arguments}}
}

// Describe sends the scraper's families.
func (c *ScraperCollector) Describe(out chan<- *prometheus.Desc) { c.Scraper.Describe(out) }

// Collect scrapes with the scraper and keeps its error.
func (c *ScraperCollector) Collect(out chan<- prometheus.Metric) {
	c.Err = c.Scraper.Scrape(context.Background(), c.Command, out)
}
