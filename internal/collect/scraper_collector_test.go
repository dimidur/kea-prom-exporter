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
// own: it describes the scraper's families, and each collection scrapes,
// running the read the scraper returns as a round does, with the scraper's
// commands sent through the caller it was built with, logging
// to log, or nowhere while log is nil, with readings as what the round's
// replies have said so far, nothing while readings is nil, and keeps the
// recorder of how its commands went.
type scraperCollector struct {
	scraper  scraper
	log      *slog.Logger
	readings *roundReadings
	recorder *outcomeRecorder

	caller Caller
}

// newScraperCollector returns a scraperCollector of subject, its commands
// sent through caller, logging nowhere.
func newScraperCollector(subject scraper, caller Caller) *scraperCollector {
	return &scraperCollector{scraper: subject, caller: caller}
}

// scraperCollectorOf returns a scraperCollector of subject, logging nowhere,
// against a Kea that answers each of its commands with arguments, or with no
// reply while arguments is nil.
func scraperCollectorOf(subject scraper, arguments json.RawMessage) *scraperCollector {
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{}}
	for _, name := range subject.Commands() {
		kea.Replies[name] = arguments
	}
	return newScraperCollector(subject, kea)
}

// Describe sends the scraper's families.
func (c *scraperCollector) Describe(out chan<- *prometheus.Desc) { c.scraper.Describe(out) }

// Collect scrapes with the scraper, logging to log, with readings, and keeps
// the recorder.
func (c *scraperCollector) Collect(out chan<- prometheus.Metric) {
	log := c.log
	if log == nil {
		log = logtest.QuietLogger
	}
	readings := c.readings
	if readings == nil {
		readings = &roundReadings{}
	}
	c.recorder = newOutcomeRecorder(c.caller, c.scraper.Commands())
	if read := c.scraper.Scrape(context.Background(), c.recorder, readings, out, log); read != nil {
		defer read.release()
		runReads(context.Background(), []pagedRead{read}, out)
	}
}

// outcome returns how command went in the last collection.
func (c *scraperCollector) outcome(command string) commandOutcome {
	return c.recorder.outcome(command)
}

func TestAScraperCollectorRunsOneScraperAsARegistryDoes(t *testing.T) {
	// A scraper on its own is gathered with its command sent through the
	// caller, and how its command went stays readable. With no logger set,
	// the scraper still gets one to log to: a nil one would panic on its
	// first record.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"first": json.RawMessage(`{}`)}}
	collector := newScraperCollector(sendOnly("first"), kea)
	failing := newScraperCollector(sendOnly("first"), &collecttest.Kea{})

	// Act
	families := promtest.Gather(t, collector)
	promtest.Gather(t, failing)

	// Assert
	sent := kea.Commands()
	if len(families) != 0 || collector.outcome("first").kind != succeeded || !slices.Equal(sent, []string{"first"}) {
		t.Errorf("gathered %d families with %+v, sending %q; want none, first succeeded, the scraper's command",
			len(families), collector.outcome("first"), sent)
	}
	if !failing.outcome("first").metricsMissing() {
		t.Errorf("the failed command went %+v, want failed", failing.outcome("first"))
	}
}

func TestAScraperCollectorScrapesWithItsLogger(t *testing.T) {
	// A test that reads what a scraper logs sets the logger, and the scraper
	// must log there.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	collector := newScraperCollector(sendOnly("first"), &collecttest.Kea{})
	collector.log = logger

	// Act
	promtest.CollectAll(collector)

	// Assert
	if logged := records.Values("scraped", "command"); !slices.Equal(logged, []string{"first"}) {
		t.Errorf("the scraper logged %q to the collector's logger, want its command", logged)
	}
}
