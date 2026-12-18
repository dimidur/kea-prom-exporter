package collect

// The scrape round: it runs each scraper it was given and reports how the
// round went, as a Prometheus collector of one round under its context.
//
// One reason to change: how a scrape round runs, and so what its outcome is.
// How long a round may run is gather.go.

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// scraperHealth is a scraper and how often its command has failed.
type scraperHealth struct {
	scraper scraper

	// Cumulative failures since exporter start. Atomic: rounds may run
	// concurrently, and a plain counter increment there is a data race.
	failures atomic.Uint64
}

// RoundRunner runs rounds of its scrapers, each followed by the round's
// report on itself. It outlives a round, since its failure counts are
// cumulative.
type RoundRunner struct {
	// log is where a failed command is logged, and where each scraper logs.
	log *slog.Logger
	// now is the clock the round's duration is measured by.
	now    func() time.Time
	caller Caller

	// In the order their commands are sent, one after the other.
	scrapers []*scraperHealth
}

// NewRoundRunner returns the RoundRunner that scrapes caller with the
// exporter's scrapers, logging a failed command to log and passing log to
// each scraper's Scrape, and reading the time, for the round's duration and
// for any scraper that reports times, from now.
func NewRoundRunner(caller Caller, log *slog.Logger, now func() time.Time) *RoundRunner {
	return newRoundRunner(caller, newScrapers(now), log, now)
}

// newRoundRunner returns the RoundRunner that scrapes caller with scrapers,
// in order, as NewRoundRunner describes. It panics if the metric descriptors
// are inconsistent, as prometheus.MustRegister does, so that stops the
// exporter at start rather than failing every round.
func newRoundRunner(caller Caller, scrapers []scraper, log *slog.Logger, now func() time.Time) *RoundRunner {
	built := &RoundRunner{log: log, now: now, caller: caller}
	for _, member := range scrapers {
		built.scrapers = append(built.scrapers, &scraperHealth{scraper: member})
	}
	// Built here only for the check its registration makes.
	built.registry(context.Background())
	return built
}

// registry returns a registry holding the collector of one round under ctx.
// It panics, as prometheus.MustRegister does, if the runner's metric
// descriptors are inconsistent.
func (r *RoundRunner) registry(ctx context.Context) *prometheus.Registry {
	registry := prometheus.NewRegistry()
	registry.MustRegister(r.collectorFor(ctx))
	return registry
}

// collectorFor returns the prometheus.Collector whose Collect runs one round
// under ctx: every command of the round is sent under it, so its deadline
// bounds the whole round.
func (r *RoundRunner) collectorFor(ctx context.Context) prometheus.Collector {
	return roundCollector{runner: r, ctx: ctx}
}

// describe sends the exporter's own metric families, then each scraper's.
func (r *RoundRunner) describe(out chan<- *prometheus.Desc) {
	for _, desc := range []*prometheus.Desc{up, commandUp, scrapeErrors, scrapeDuration} {
		out <- desc
	}
	for _, health := range r.scrapers {
		health.scraper.Describe(out)
	}
}

// collect runs one round of its scrapers under ctx, each command sent through
// the caller, and sends what the replies yield, followed by the round's own
// health metrics.
func (r *RoundRunner) collect(ctx context.Context, out chan<- prometheus.Metric) {
	start := r.now()

	errs := make([]error, len(r.scrapers))
	for i, health := range r.scrapers {
		errs[i] = health.scraper.Scrape(ctx, command{caller: r.caller, name: health.scraper.CommandName()}, out, r.log)
	}

	// The up gauge is 0 if ANY command failed. Reporting 1 while part of the
	// metric set is silently missing is worse than reporting down: an alert
	// on the up gauge at 0 would never see a partly broken scrape.
	allUp := true
	for i, health := range r.scrapers {
		if errs[i] != nil {
			allUp = false
		}
		if isKeaFailure(errs[i]) {
			r.log.Error("control command failed", "command", health.scraper.CommandName(), "err", errs[i])
		}
	}
	out <- prometheus.MustNewConstMetric(up, prometheus.GaugeValue, boolToFloat64(allUp))

	// Per-command health and error counters, so which command failed is
	// visible without reading logs.
	for i, health := range r.scrapers {
		emitCommandHealth(out, health, errs[i])
	}

	// Emitted last so it covers everything above it, including the failure
	// paths: a scrape that timed out is exactly the one worth timing.
	out <- prometheus.MustNewConstMetric(scrapeDuration, prometheus.GaugeValue,
		r.now().Sub(start).Seconds())
}

// isKeaFailure is whether err is a failure on Kea's side: any error but a
// cancellation, which comes from whoever the round runs for, such as a
// scrape whose client went away, and says nothing about Kea.
func isKeaFailure(err error) bool {
	return err != nil && !errors.Is(err, context.Canceled)
}

// roundCollector is the prometheus.Collector of a runner's rounds under one
// context.
type roundCollector struct {
	runner *RoundRunner
	ctx    context.Context
}

// Describe sends the runner's metric families.
func (c roundCollector) Describe(out chan<- *prometheus.Desc) { c.runner.describe(out) }

// Collect runs one round of the runner under the collector's context.
func (c roundCollector) Collect(out chan<- prometheus.Metric) { c.runner.collect(c.ctx, out) }

// emitCommandHealth sends the command's up gauge and its count of failures
// for the command of health's scraper, counting err as one more failure
// when it is a failure on Kea's side.
func emitCommandHealth(out chan<- prometheus.Metric, health *scraperHealth, err error) {
	count := health.failures.Load()
	if isKeaFailure(err) {
		count = health.failures.Add(1)
	}
	name := health.scraper.CommandName()
	out <- prometheus.MustNewConstMetric(commandUp, prometheus.GaugeValue, boolToFloat64(err == nil), name)
	out <- prometheus.MustNewConstMetric(scrapeErrors, prometheus.CounterValue, float64(count), name)
}
