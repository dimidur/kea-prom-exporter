package status_test

import (
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/scrape/scrapetest"
	"github.com/dimidur/kea-prom-exporter/internal/status"
)

// The status-get part as the tests scrape it, and the payloads they scrape it
// with.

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

// scraping is the part on its own, logging nowhere, scraping at scrapedAt,
// with Kea answering status-get with arguments.
func scraping(arguments json.RawMessage) *scrapetest.PartCollector {
	return scrapingWith(scrapetest.QuietLogger, arguments)
}

// scrapingWith is scraping, logging to logger.
func scrapingWith(logger *slog.Logger, arguments json.RawMessage) *scrapetest.PartCollector {
	return scrapetest.Answering(status.NewPart(logger, scrapetest.ClockAt(scrapedAt).Now), arguments)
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

// within is the object at key in arguments, for an edit that changes part of
// a captured field rather than replacing it.
func within(arguments map[string]any, key string) map[string]any {
	return arguments[key].(map[string]any)
}
