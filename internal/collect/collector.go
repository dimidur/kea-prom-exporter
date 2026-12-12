package collect

// The Prometheus collector: one scrape round, which runs each scraper it was
// given and reports how the round went.
//
// One reason to change: how a scrape round runs, and so what its outcome is.

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// scraperHealth is a scraper and how often its command has failed.
type scraperHealth struct {
	scraper Scraper

	// Cumulative failures since exporter start. Atomic: Prometheus may call
	// Collect concurrently for overlapping scrapes, and a plain counter
	// increment there is a data race.
	failures atomic.Uint64
}

// Collector implements prometheus.Collector: each collection runs one round
// of its scrapers, followed by the round's report on itself.
type Collector struct {
	// log is where a failed command is logged, and where each scraper logs.
	log *slog.Logger
	// now is the clock the round's duration is measured by.
	now    func() time.Time
	caller Caller

	// In the order their commands are sent, one after the other.
	scrapers []*scraperHealth
}

// NewCollector returns a collector that scrapes caller with scrapers, in
// order, logging a failed command to log and passing log to each scraper's
// Scrape, and timing each round by now.
func NewCollector(caller Caller, scrapers Scrapers, log *slog.Logger, now func() time.Time) *Collector {
	built := &Collector{log: log, now: now, caller: caller}
	for _, scraper := range scrapers {
		built.scrapers = append(built.scrapers, &scraperHealth{scraper: scraper})
	}
	return built
}

// MaxScrapeDuration is the longest a legitimate scrape can take: the command
// of every scraper running to commandTimeout in turn.
func (c *Collector) MaxScrapeDuration(commandTimeout time.Duration) time.Duration {
	return time.Duration(len(c.scrapers)) * commandTimeout
}

// Describe sends the exporter's own metric families, then each scraper's.
func (c *Collector) Describe(out chan<- *prometheus.Desc) {
	for _, desc := range []*prometheus.Desc{up, commandUp, scrapeErrors, scrapeDuration} {
		out <- desc
	}
	for _, health := range c.scrapers {
		health.scraper.Describe(out)
	}
}

// Collect runs one round of its scrapers, each command sent through the
// caller, and sends what the replies yield, followed by the round's own
// health metrics.
func (c *Collector) Collect(out chan<- prometheus.Metric) {
	// No deadline here: the caller bounds each command itself.
	ctx := context.Background()
	start := c.now()

	errs := make([]error, len(c.scrapers))
	for i, health := range c.scrapers {
		errs[i] = health.scraper.Scrape(ctx, command{caller: c.caller, name: health.scraper.CommandName()}, out, c.log)
	}

	// The up gauge is 0 if ANY command failed. Reporting 1 while part of the
	// metric set is silently missing is worse than reporting down: an alert
	// on the up gauge at 0 would never see a partly broken scrape.
	allUp := true
	for i, health := range c.scrapers {
		if errs[i] != nil {
			c.log.Error("control command failed", "command", health.scraper.CommandName(), "err", errs[i])
			allUp = false
		}
	}
	out <- prometheus.MustNewConstMetric(up, prometheus.GaugeValue, boolToFloat64(allUp))

	// Per-command health and error counters, so which command failed is
	// visible without reading logs.
	for i, health := range c.scrapers {
		emitCommandHealth(out, health, errs[i])
	}

	// Emitted last so it covers everything above it, including the failure
	// paths: a scrape that timed out is exactly the one worth timing.
	out <- prometheus.MustNewConstMetric(scrapeDuration, prometheus.GaugeValue,
		c.now().Sub(start).Seconds())
}

// emitCommandHealth sends the command's up gauge and its count of failures
// for the command of health's scraper, counting err, if any, as one more
// failure.
func emitCommandHealth(out chan<- prometheus.Metric, health *scraperHealth, err error) {
	count := health.failures.Load()
	if err != nil {
		count = health.failures.Add(1)
	}
	name := health.scraper.CommandName()
	out <- prometheus.MustNewConstMetric(commandUp, prometheus.GaugeValue, boolToFloat64(err == nil), name)
	out <- prometheus.MustNewConstMetric(scrapeErrors, prometheus.CounterValue, float64(count), name)
}
