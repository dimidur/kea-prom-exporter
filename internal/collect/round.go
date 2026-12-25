package collect

// The scrape round: it runs each scraper it was given and reports how the
// round and each command went, as a Prometheus collector of one round under
// its context.
//
// One reason to change: how a scrape round runs, and so what its outcome is.
// How long a round may run is gather.go; how each command went in a round is
// command_outcome.go, and what its health carries across rounds is
// command_health.go.

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// scraperCommands is a scraper and the health of each command it declares,
// in the order it declares them.
type scraperCommands struct {
	scraper  scraper
	commands []*commandHealth
}

// declared returns the commands the scraper declares.
func (s scraperCommands) declared() []string {
	names := make([]string, len(s.commands))
	for i, health := range s.commands {
		names[i] = health.name
	}
	return names
}

// scraperRound is a scraper and how its commands went in one round, as its
// recorder recorded them.
type scraperRound struct {
	scraperCommands
	recorder *outcomeRecorder
}

// commandRound is a command's health and how the command went in one round.
type commandRound struct {
	health  *commandHealth
	outcome commandOutcome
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

	// In the order they run, one after the other; the reads they return
	// take their turns in the same order.
	scrapers []scraperCommands
}

// NewRoundRunner returns the RoundRunner that scrapes caller with the
// exporter's scrapers, those options turn on included, logging a failed
// command to log and passing log to each scraper as it is built and to its
// Scrape, and reading the time, for the round's duration and for any
// scraper that reports or paces by time, from now.
func NewRoundRunner(caller Caller, options Options, log *slog.Logger, now func() time.Time) *RoundRunner {
	return newRoundRunner(caller, newScrapers(options, now, log), log, now)
}

// newRoundRunner returns the RoundRunner that scrapes caller with scrapers,
// in order, as NewRoundRunner describes. It panics if a scraper declares no
// command, if a command is declared twice, or if the metric descriptors are
// inconsistent, as prometheus.MustRegister does, so each stops the exporter
// at start rather than failing every round.
func newRoundRunner(caller Caller, scrapers []scraper, log *slog.Logger, now func() time.Time) *RoundRunner {
	built := &RoundRunner{log: log, now: now, caller: caller}
	taken := map[string]bool{}
	for _, member := range scrapers {
		withCommands := scraperCommands{scraper: member}
		for _, name := range member.Commands() {
			if taken[name] {
				panic(fmt.Sprintf("collect: command %q is declared twice", name))
			}
			taken[name] = true
			withCommands.commands = append(withCommands.commands, &commandHealth{name: name})
		}
		if len(withCommands.commands) == 0 {
			panic(fmt.Sprintf("collect: scraper %T declares no command", member))
		}
		built.scrapers = append(built.scrapers, withCommands)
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
	for _, member := range r.scrapers {
		member.scraper.Describe(out)
	}
}

// collect runs one round of its scrapers under ctx, each command sent through
// the caller, and sends what the replies yield, followed by the round's own
// health metrics. The scrapers run in order, each reading what the replies
// of those before it said; then the reads they returned, which can stop
// between calls, take the time left in turns, as runInTurns does, and each
// finishes. Each read's slot is released however the round ends, a panic
// included, so a later round may read.
func (r *RoundRunner) collect(ctx context.Context, out chan<- prometheus.Metric) {
	start := r.now()

	readings := &roundReadings{}
	scraped := make([]scraperRound, 0, len(r.scrapers))
	var reads []pagedRead
	defer func() {
		for _, read := range reads {
			read.release()
		}
	}()
	for _, member := range r.scrapers {
		recorder := newOutcomeRecorder(r.caller, member.declared())
		scraped = append(scraped, scraperRound{scraperCommands: member, recorder: recorder})
		if read := member.scraper.Scrape(ctx, recorder, readings, out, r.log); read != nil {
			reads = append(reads, read)
		}
	}
	runReads(ctx, reads, out)

	var commands []commandRound
	for _, member := range scraped {
		for _, health := range member.commands {
			commands = append(commands, commandRound{health: health, outcome: member.recorder.outcome(health.name)})
		}
	}

	// The up gauge is 0 if ANY command's metrics are missing: a command
	// failed and the metrics read last were not sent in their place.
	// Reporting 1 while part of the metric set is silently missing is worse
	// than reporting down: an alert on the up gauge at 0 would never see a
	// partly broken scrape. A cancelled command says nothing about Kea, so
	// it is not logged.
	allUp := true
	for _, command := range commands {
		if command.outcome.metricsMissing() {
			allUp = false
		}
		if command.outcome.kind == failed && !command.outcome.cancelled() {
			r.log.Error("control command failed", "command", command.health.name, "err", command.outcome.err)
		}
	}
	out <- prometheus.MustNewConstMetric(up, prometheus.GaugeValue, boolToFloat64(allUp))

	// Per-command health and error counters, so which command failed is
	// visible without reading logs.
	for _, command := range commands {
		command.health.report(out, command.outcome)
	}

	// Emitted last so it covers everything above it, including the failure
	// paths: a scrape that timed out is exactly the one worth timing.
	out <- prometheus.MustNewConstMetric(scrapeDuration, prometheus.GaugeValue,
		r.now().Sub(start).Seconds())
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
