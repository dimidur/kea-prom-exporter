package collecttest

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for scraper.go: one scraper run on its own.

// sendingScraper is a scraper that logs its command, sends it, exports
// nothing, and returns what the command returned.
type sendingScraper struct{ name string }

// Command is the scraper's command.
func (s sendingScraper) Command() string { return s.name }

// Describe sends nothing.
func (sendingScraper) Describe(chan<- *prometheus.Desc) {}

// Scrape logs the command to log, sends it and returns its error.
func (s sendingScraper) Scrape(ctx context.Context, command collect.Command, _ chan<- prometheus.Metric, log *slog.Logger) error {
	log.Info("scraped", "command", s.name)
	_, err := command.Send(ctx)
	return err
}

func TestAScraperCollectorRunsOneScraperAsARegistryDoes(t *testing.T) {
	// A scraper on its own is gathered under its own command, and the
	// scrape's error stays readable. With no logger set, the scraper still
	// gets one to log to: a nil one would panic on its first record.

	// Arrange
	collector := NewScraperCollector(sendingScraper{name: "first"}, json.RawMessage(`{}`))
	failing := &ScraperCollector{Scraper: sendingScraper{name: "first"}, Command: StubCommand{Err: errors.New("no reply")}}

	// Act
	families := promtest.Gather(t, collector)
	promtest.Gather(t, failing)

	// Assert
	if len(families) != 0 || collector.Err != nil || collector.Command.Name() != "first" {
		t.Errorf("gathered %d families with %v under %q, want none, no error, the scraper's command",
			len(families), collector.Err, collector.Command.Name())
	}
	if failing.Err == nil {
		t.Error("the failed scrape's error was not kept")
	}
}

func TestAScraperCollectorScrapesWithItsLogger(t *testing.T) {
	// A test that reads what a scraper logs sets the logger, and the scraper
	// must log there.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelInfo)
	collector := NewScraperCollector(sendingScraper{name: "first"}, json.RawMessage(`{}`))
	collector.Log = logger

	// Act
	promtest.CollectAll(collector)

	// Assert
	if logged := records.Values("scraped", "command"); !slices.Equal(logged, []string{"first"}) {
		t.Errorf("the scraper logged %q to the collector's logger, want its command", logged)
	}
}
