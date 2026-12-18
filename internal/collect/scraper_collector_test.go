package collect

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// One scraper run on its own as a collector, and its tests.

// scraperCollector is a prometheus.Collector that runs one scraper on its
// own: it describes the scraper's families, and each collection scrapes with
// the scraper's command sent through the caller it was built with, logging
// to log, or nowhere while log is nil, and keeps the scrape's error in err.
type scraperCollector struct {
	scraper scraper
	log     *slog.Logger
	err     error

	request command
}

// newScraperCollector returns a scraperCollector of subject, its command
// sent through caller, logging nowhere.
func newScraperCollector(subject scraper, caller Caller) *scraperCollector {
	return &scraperCollector{scraper: subject, request: command{caller: caller, name: subject.CommandName()}}
}

// scraperCollectorOf returns a scraperCollector of subject, logging nowhere,
// against a Kea that answers its command with arguments, or with no reply
// while arguments is nil.
func scraperCollectorOf(subject scraper, arguments json.RawMessage) *scraperCollector {
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{subject.CommandName(): arguments}}
	return newScraperCollector(subject, kea)
}

// Describe sends the scraper's families.
func (c *scraperCollector) Describe(out chan<- *prometheus.Desc) { c.scraper.Describe(out) }

// Collect scrapes with the scraper, logging to log, and keeps its error.
func (c *scraperCollector) Collect(out chan<- prometheus.Metric) {
	log := c.log
	if log == nil {
		log = logtest.QuietLogger
	}
	c.err = c.scraper.Scrape(context.Background(), c.request, out, log)
}

func TestAScraperCollectorRunsOneScraperAsARegistryDoes(t *testing.T) {
	// A scraper on its own is gathered with its command sent through the
	// caller, and the scrape's error stays readable. With no logger set, the
	// scraper still gets one to log to: a nil one would panic on its first
	// record.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"first": json.RawMessage(`{}`)}}
	collector := newScraperCollector(sendOnlyScraper{name: "first"}, kea)
	failing := newScraperCollector(sendOnlyScraper{name: "first"}, &collecttest.Kea{})

	// Act
	families := promtest.Gather(t, collector)
	promtest.Gather(t, failing)

	// Assert
	sent := kea.Commands()
	if len(families) != 0 || collector.err != nil || !slices.Equal(sent, []string{"first"}) {
		t.Errorf("gathered %d families with %v, sending %q; want none, no error, the scraper's command",
			len(families), collector.err, sent)
	}
	if failing.err == nil {
		t.Error("the failed scrape's error was not kept")
	}
}

func TestAScraperCollectorScrapesWithItsLogger(t *testing.T) {
	// A test that reads what a scraper logs sets the logger, and the scraper
	// must log there.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	collector := newScraperCollector(sendOnlyScraper{name: "first"}, &collecttest.Kea{})
	collector.log = logger

	// Act
	promtest.CollectAll(collector)

	// Assert
	if logged := records.Values("scraped", "command"); !slices.Equal(logged, []string{"first"}) {
		t.Errorf("the scraper logged %q to the collector's logger, want its command", logged)
	}
}
