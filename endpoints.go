package main

// Building the handlers of the exporter's metric paths.
//
// One reason to change: which metrics each path serves.

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/kea"
	"github.com/prometheus/client_golang/prometheus"
)

// endpoints builds the handlers of the metric paths, all with the same
// exports, transport, clock and time limits. own holds the exporter's own
// metrics, the count of every handler's failed gathers among them.
type endpoints struct {
	exports   collect.Options
	transport http.RoundTripper
	now       func() time.Time
	timeouts  scrapeTimeouts
	own       *prometheus.Registry
	log       *slog.Logger
}

// metrics returns the handler of the exporter's own metrics, together with
// those of the Kea that single names unless it is nil.
func (e endpoints) metrics(single *kea.Settings) *scrapeHandler {
	gathered := jointGatherer{immediateGatherer{e.own}}
	if single != nil {
		gathered = append(gathered, e.rounds(*single, e.log))
	}
	return e.serving(gathered, e.log)
}

// probe returns the handler of targets, each served by its name with the
// metrics of its Kea alone and logging with its name. Each target has a round
// runner of its own, so what one Kea answered never shows in another's.
func (e endpoints) probe(targets []target) *probeHandler {
	handlers := make(map[targetName]http.Handler, len(targets))
	for _, target := range targets {
		log := e.log.With("target", string(target.name))
		log.Info("target served", "path", "/probe")
		handlers[target.name] = e.serving(e.rounds(target.settings, log), log)
	}
	return newProbeHandler(handlers, e.log)
}

// rounds returns the runner of rounds against the Kea that settings name,
// logging to log.
func (e endpoints) rounds(settings kea.Settings, log *slog.Logger) *collect.RoundRunner {
	return newKeaRoundRunner(settings, e.exports, e.transport, log, e.now)
}

// serving returns the handler that answers each scrape with what gathered
// gathers for it, logging to log.
func (e endpoints) serving(gathered contextGatherer, log *slog.Logger) *scrapeHandler {
	return newScrapeHandler(gathered, e.own, e.timeouts, log, errorLogFor(log))
}

// newKeaRoundRunner returns the runner of the exporter's rounds against the
// Kea that settings name, with the exports options turn on, its commands
// sent through transport, logging to log and reading the time from now.
func newKeaRoundRunner(settings kea.Settings, options collect.Options, transport http.RoundTripper, log *slog.Logger, now func() time.Time) *collect.RoundRunner {
	return collect.NewRoundRunner(kea.NewClient(settings, transport), options, log, now)
}
