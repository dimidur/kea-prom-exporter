package collecttest

// One scraper run on its own, as a prometheus.Collector, against a stub
// command that returns set arguments.
//
// One reason to change: how one scraper is run without a round.

import (
	"context"
	"encoding/json"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/prometheus/client_golang/prometheus"
)

// StubCommand is a collect.BoundCommand named Command whose Send returns
// Arguments, or fails with Err when that is set.
type StubCommand struct {
	Command   string
	Arguments json.RawMessage
	Err       error
}

// Name returns Command.
func (c StubCommand) Name() string { return c.Command }

// Send returns Arguments, or Err when that is set.
func (c StubCommand) Send(context.Context) (json.RawMessage, error) {
	if c.Err != nil {
		return nil, c.Err
	}
	return c.Arguments, nil
}

// ScraperCollector is one scraper on its own as a prometheus.Collector,
// scraping Command on every collection. Err is what the last scrape
// returned.
type ScraperCollector struct {
	Scraper collect.Scraper
	Command collect.BoundCommand
	Err     error
}

// NewScraperCollector returns a ScraperCollector that runs scraper on its
// own, its command stubbed to return arguments.
func NewScraperCollector(scraper collect.Scraper, arguments json.RawMessage) *ScraperCollector {
	return &ScraperCollector{Scraper: scraper, Command: StubCommand{Command: scraper.Command(), Arguments: arguments}}
}

// Describe sends the scraper's families.
func (c *ScraperCollector) Describe(out chan<- *prometheus.Desc) { c.Scraper.Describe(out) }

// Collect scrapes with the scraper and keeps its error.
func (c *ScraperCollector) Collect(out chan<- prometheus.Metric) {
	c.Err = c.Scraper.Scrape(context.Background(), c.Command, out)
}
