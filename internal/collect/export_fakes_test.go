package collect

// The fakes collect's external tests, in package collect_test, need from
// inside collect: a key counter that records what it is given, which the
// internal tests use too and so cannot live in collecttest, and one scraper
// run on its own as a collector, which builds a Command.
//
// One reason to change: what collect's tests can stand in with.

import (
	"context"
	"log/slog"
	"slices"

	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/prometheus/client_golang/prometheus"
)

// KeyCounter is a noter, and a counter of the keys a scraper cannot read,
// that records each key it is given, in order, repeats included, and how
// many times it was emitted. It describes and emits nothing. Its zero value
// is ready to use. It is not safe for concurrent use.
type KeyCounter struct {
	Keys  []string
	Emits int
}

// Note records key.
func (c *KeyCounter) Note(key string) { c.Add(key) }

// Add records key and reports whether it was not added before.
func (c *KeyCounter) Add(key string) (first bool) {
	first = !slices.Contains(c.Keys, key)
	c.Keys = append(c.Keys, key)
	return first
}

// Describe sends nothing.
func (*KeyCounter) Describe(chan<- *prometheus.Desc) {}

// Emit records that it was called, and sends nothing.
func (c *KeyCounter) Emit(chan<- prometheus.Metric) { c.Emits++ }

// ScraperCollector is a prometheus.Collector of one scraper on its own: it
// describes the scraper's families, and each collection scrapes with the
// scraper's command sent through the caller it was built with, logging to
// Log, or nowhere while Log is nil, and keeps the scrape's error in Err.
type ScraperCollector struct {
	Scraper Scraper
	Log     *slog.Logger
	Err     error

	command Command
}

// NewScraperCollector returns a ScraperCollector of scraper, its command
// sent through caller, logging nowhere.
func NewScraperCollector(scraper Scraper, caller Caller) *ScraperCollector {
	return &ScraperCollector{Scraper: scraper, command: Command{caller: caller, name: scraper.Command()}}
}

// Describe sends the scraper's families.
func (c *ScraperCollector) Describe(out chan<- *prometheus.Desc) { c.Scraper.Describe(out) }

// Collect scrapes with the scraper, logging to Log, and keeps its error.
func (c *ScraperCollector) Collect(out chan<- prometheus.Metric) {
	log := c.Log
	if log == nil {
		log = logtest.QuietLogger
	}
	c.Err = c.Scraper.Scrape(context.Background(), c.command, out, log)
}
