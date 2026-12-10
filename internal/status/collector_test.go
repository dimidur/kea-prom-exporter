package status_test

import (
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/status"
)

// The status-get scraper run on its own, and the payloads it is run with.

// scrapedAt is when every test's scrape happens, by its own clock: late in a
// second, as a real scrape can be, so a time that kept the fraction or
// rounded it to the nearest second would show.
var scrapedAt = time.Unix(1_800_000_000, 900_000_000)

// The uptime and reload, in seconds, of the primary's status-get capture
// (keatest.StatusGet).
const (
	captureUptime = 858102
	captureReload = 690861
)

// collectorOf returns a collector of the status-get scraper on its own,
// logging nowhere, scraping at scrapedAt, its command stubbed to return
// arguments.
func collectorOf(arguments json.RawMessage) *collecttest.ScraperCollector {
	return collectorLoggingTo(logtest.QuietLogger, arguments)
}

// collectorLoggingTo returns collectorOf(arguments), logging to logger.
func collectorLoggingTo(logger *slog.Logger, arguments json.RawMessage) *collecttest.ScraperCollector {
	return collecttest.NewScraperCollector(status.NewScraper(logger, clocktest.At(scrapedAt).Now), arguments)
}

// statusCaptures are the status-get captures, all of a healthy daemon: the
// two peers of a live HA pair, and the Kea the compatibility check runs.
var statusCaptures = []string{keatest.StatusGet, keatest.StatusGetStandby, keatest.StatusGetNoHA}

// capture is the arguments of the primary's live status-get capture.
func capture(t *testing.T) json.RawMessage {
	t.Helper()
	return keatest.Arguments(t, keatest.StatusGet)
}

// derived is the primary's capture edited by edit.
func derived(t *testing.T, edit func(arguments map[string]any)) json.RawMessage {
	t.Helper()
	return keatest.DerivedArguments(t, keatest.StatusGet, edit)
}

// objectAt returns the object at key in arguments. Arguments without one
// there fail the test.
func objectAt(t testing.TB, arguments map[string]any, key string) map[string]any {
	t.Helper()
	object, ok := arguments[key].(map[string]any)
	if !ok {
		t.Fatalf("no object at %s in the arguments", key)
	}
	return object
}
