package collect_test

import (
	"encoding/json"
	"log/slog"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for export_fakes_test.go: the fakes collect's tests share.

func TestAKeyCounterRecordsEveryKeyAndSendsNothing(t *testing.T) {
	// A scraper test reads back every key the scraper noted, repeats
	// included, and how often the count was sent. Add reports a first
	// sighting as a real counter does, so a scraper logs as it would in
	// production; Note records as Add does; Describe and Emit send nothing,
	// since the real count is not what a scraper test checks.

	// Arrange
	var counter collect.KeyCounter
	described := make(chan *prometheus.Desc, 1)
	emitted := make(chan prometheus.Metric, 1)

	// Act
	var firsts []bool
	for _, key := range []string{"a", "b", "a"} {
		firsts = append(firsts, counter.Add(key))
	}
	counter.Note("c")
	counter.Describe(described)
	counter.Emit(emitted)

	// Assert
	if want := []string{"a", "b", "a", "c"}; !slices.Equal(counter.Keys, want) {
		t.Errorf("Keys = %q, want %q", counter.Keys, want)
	}
	if want := []bool{true, true, false}; !slices.Equal(firsts, want) {
		t.Errorf("Add(a, b, a) reported %v, want %v", firsts, want)
	}
	if counter.Emits != 1 || len(emitted) != 0 || len(described) != 0 {
		t.Errorf("Emit recorded %d calls and sent %d metrics, Describe sent %d descriptors; want 1, none and none",
			counter.Emits, len(emitted), len(described))
	}
}

func TestAScraperCollectorRunsOneScraperAsARegistryDoes(t *testing.T) {
	// A scraper on its own is gathered with its command sent through the
	// caller, and the scrape's error stays readable. With no logger set, the
	// scraper still gets one to log to: a nil one would panic on its first
	// record.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"first": json.RawMessage(`{}`)}}
	collector := collect.NewScraperCollector(sendOnlyScraper{name: "first"}, kea)
	failing := collect.NewScraperCollector(sendOnlyScraper{name: "first"}, &collecttest.Kea{})

	// Act
	families := promtest.Gather(t, collector)
	promtest.Gather(t, failing)

	// Assert
	var sent []string
	for _, call := range kea.Calls() {
		sent = append(sent, call.Command)
	}
	if len(families) != 0 || collector.Err != nil || !slices.Equal(sent, []string{"first"}) {
		t.Errorf("gathered %d families with %v, sending %q; want none, no error, the scraper's command",
			len(families), collector.Err, sent)
	}
	if failing.Err == nil {
		t.Error("the failed scrape's error was not kept")
	}
}

func TestAScraperCollectorScrapesWithItsLogger(t *testing.T) {
	// A test that reads what a scraper logs sets the logger, and the scraper
	// must log there.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	collector := collect.NewScraperCollector(sendOnlyScraper{name: "first"}, &collecttest.Kea{})
	collector.Log = logger

	// Act
	promtest.CollectAll(collector)

	// Assert
	if logged := records.Values("scraped", "command"); !slices.Equal(logged, []string{"first"}) {
		t.Errorf("the scraper logged %q to the collector's logger, want its command", logged)
	}
}
