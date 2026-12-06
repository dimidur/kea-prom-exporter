package scrape

// The Prometheus collector: one scrape round, which runs each part it was
// given and reports on its own work.
//
// One reason to change: how a scrape round runs and what the exporter says
// about its own work (kea_up, per-command health, scrape duration).

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// SelfReport is how a collector reports on its own work: where command
// failures and what Kea reports that the exporter cannot read are logged, and
// the clock its scrape duration is measured by.
type SelfReport struct {
	Log *slog.Logger
	Now func() time.Time
}

// partHealth is one part of a scrape round and how often its command has
// failed.
type partHealth struct {
	part Part

	// Cumulative failures since exporter start. Atomic: Prometheus may call
	// Collect concurrently for overlapping scrapes, and a plain counter
	// increment there is a data race.
	failures atomic.Uint64
}

// Collector implements prometheus.Collector. Each /metrics scrape triggers
// one round of its parts, followed by the round's report on itself.
type Collector struct {
	report SelfReport
	caller Caller

	// In the order their commands are sent, one after the other.
	parts []*partHealth
}

// NewCollector returns a collector that scrapes caller with parts, in order,
// and reports on its own work through report.
func NewCollector(caller Caller, parts []Part, report SelfReport) *Collector {
	built := &Collector{report: report, caller: caller}
	for _, part := range parts {
		built.parts = append(built.parts, &partHealth{part: part})
	}
	return built
}

// MaxScrapeDuration is the longest a legitimate scrape can take: the command
// of every part running to commandTimeout in turn.
func (c *Collector) MaxScrapeDuration(commandTimeout time.Duration) time.Duration {
	return time.Duration(len(c.parts)) * commandTimeout
}

// Describe sends the exporter's own metric families, then each part's.
func (c *Collector) Describe(out chan<- *prometheus.Desc) {
	for _, desc := range []*prometheus.Desc{up, commandUp, scrapeErrors, scrapeDuration} {
		out <- desc
	}
	for _, health := range c.parts {
		health.part.Describe(out)
	}
}

// Collect runs one round of its parts against Kea and sends what it yields,
// followed by the exporter's own health metrics.
func (c *Collector) Collect(out chan<- prometheus.Metric) {
	// No deadline here: the caller bounds each command itself.
	ctx := context.Background()
	start := c.report.Now()

	errs := make([]error, len(c.parts))
	for i, health := range c.parts {
		command := callerCommand{caller: c.caller, name: health.part.Command()}
		errs[i] = health.part.Scrape(ctx, command, out)
	}

	// kea_up is 0 if ANY command failed. Reporting 1 while part of the metric
	// set is silently missing is worse than reporting down: an alert on
	// kea_up == 0 would never see a partly broken scrape.
	allUp := true
	for i, health := range c.parts {
		if errs[i] != nil {
			c.report.Log.Error("control command failed", "command", health.part.Command(), "err", errs[i])
			allUp = false
		}
	}
	out <- prometheus.MustNewConstMetric(up, prometheus.GaugeValue, boolToFloat64(allUp))

	// Per-command health and error counters, so which command failed is
	// visible without reading logs.
	for i, health := range c.parts {
		emitCommandHealth(out, health, errs[i])
	}

	// Emitted last so it covers everything above it, including the failure
	// paths: a scrape that timed out is exactly the one worth timing.
	out <- prometheus.MustNewConstMetric(scrapeDuration, prometheus.GaugeValue,
		c.report.Now().Sub(start).Seconds())
}

// emitCommandHealth sends kea_command_up and kea_scrape_errors_total for the
// command of health's part, counting err, if any, as one more failure.
func emitCommandHealth(out chan<- prometheus.Metric, health *partHealth, err error) {
	count := health.failures.Load()
	if err != nil {
		count = health.failures.Add(1)
	}
	name := health.part.Command()
	out <- prometheus.MustNewConstMetric(commandUp, prometheus.GaugeValue, boolToFloat64(err == nil), name)
	out <- prometheus.MustNewConstMetric(scrapeErrors, prometheus.CounterValue, float64(count), name)
}

// boolToFloat64 is 1 when value holds and 0 when it does not.
func boolToFloat64(value bool) float64 {
	if value {
		return 1
	}
	return 0
}
