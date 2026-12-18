package main

// Serving /metrics: each scrape gathered under its own time limit, beside
// the exporter's own metrics.
//
// One reason to change: how a /metrics request becomes a response.

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	dto "github.com/prometheus/client_model/go"
)

// writeMargin is how long past its limit a scrape's response may take to be
// written out.
const writeMargin = time.Second

// contextGatherer gathers metric families under a context, whose deadline
// bounds how long that may take.
type contextGatherer interface {
	Gather(ctx context.Context) ([]*dto.MetricFamily, error)
}

// scrapeHandler serves /metrics: a round gathered from rounds under the
// scrape's limit, together with own, the exporter's own metrics, which also
// holds promhttp's error counter. Each scrape gathers a round of its own,
// which ends when the scrape's client goes away. A failed gather is answered
// 500, counted there and written to errorLog.
type scrapeHandler struct {
	rounds   contextGatherer
	own      *prometheus.Registry
	timeouts scrapeTimeouts
	log      *slog.Logger
	errorLog *log.Logger
}

// newScrapeHandler returns the scrapeHandler gathering rounds and own,
// choosing each scrape's limit by timeouts, logging to logger and writing
// gather errors to errorLog.
func newScrapeHandler(rounds contextGatherer, own *prometheus.Registry, timeouts scrapeTimeouts, logger *slog.Logger, errorLog *log.Logger) *scrapeHandler {
	return &scrapeHandler{rounds: rounds, own: own, timeouts: timeouts, log: logger, errorLog: errorLog}
}

// ServeHTTP answers one scrape within its limit.
func (h *scrapeHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	limit, issue := h.timeouts.forHeader(r.Header.Get(scrapeTimeoutHeader))
	if issue != issueNone {
		h.log.Debug("scrape timeout header not used as sent", "header", scrapeTimeoutHeader, "reason", string(issue))
	}
	// A client that stops reading cannot hold its connection open past the
	// scrape's own limit. A ResponseWriter that does not support deadlines
	// is served without one.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(limit + writeMargin))

	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	round := prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) { return h.rounds.Gather(ctx) })
	promhttp.HandlerFor(prometheus.Gatherers{h.own, round}, promhttp.HandlerOpts{ErrorLog: h.errorLog, Registry: h.own}).ServeHTTP(w, r)
}

// longestResponse is the most time a scrape may take to be answered and
// written out.
func (h *scrapeHandler) longestResponse() time.Duration {
	return h.timeouts.longest + writeMargin
}
