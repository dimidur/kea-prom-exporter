package main

// Serving a scrape: metrics gathered under the scrape's own time limit.
//
// One reason to change: how a scrape's request becomes a response.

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

// scrapeHandler answers each scrape with what metrics gathers for it, under
// the scrape's limit and until its client goes away. A failed gather is
// answered 500, counted by promhttp's error counter, which is registered on
// failures, and written to errorLog.
type scrapeHandler struct {
	metrics  contextGatherer
	failures prometheus.Registerer
	timeouts scrapeTimeouts
	log      *slog.Logger
	errorLog *log.Logger
}

// newScrapeHandler returns the scrapeHandler gathering metrics, counting
// failed gathers on failures, choosing each scrape's limit by timeouts,
// logging to logger and writing gather errors to errorLog.
func newScrapeHandler(metrics contextGatherer, failures prometheus.Registerer, timeouts scrapeTimeouts, logger *slog.Logger, errorLog *log.Logger) *scrapeHandler {
	return &scrapeHandler{metrics: metrics, failures: failures, timeouts: timeouts, log: logger, errorLog: errorLog}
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
	gatherer := prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) { return h.metrics.Gather(ctx) })
	promhttp.HandlerFor(gatherer, promhttp.HandlerOpts{ErrorLog: h.errorLog, Registry: h.failures}).ServeHTTP(w, r)
}

// longestResponse is the most time a scrape may take to be answered and
// written out.
func (h *scrapeHandler) longestResponse() time.Duration {
	return h.timeouts.longest + writeMargin
}
