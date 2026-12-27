package main

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

// Tests for scrape_handler.go: a scrape answered within its limit, against
// fake gatherers; how a real round runs is internal/collect's to test, and
// the whole exporter's is run_test.go's. The timing tests run in a synctest
// bubble, whose clock moves only when every goroutine in it is blocked.

// handlerFor returns the scrapeHandler that gathers metrics, counts failed
// gathers on failures, limits scrapes by timeouts and logs to logger.
func handlerFor(metrics contextGatherer, failures prometheus.Registerer, timeouts scrapeTimeouts, logger *slog.Logger) *scrapeHandler {
	return newScrapeHandler(metrics, failures, timeouts, logger, errorLogFor(logger))
}

// scrapeRequest is a /metrics request carrying header as Prometheus's scrape
// timeout, or none when header is empty.
func scrapeRequest(header string) *http.Request {
	request := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	if header != "" {
		request.Header.Set(scrapeTimeoutHeader, header)
	}
	return request
}

// deadlineGatherer is a contextGatherer that gathers families and records the
// deadline of the context it was given.
type deadlineGatherer struct {
	families []*dto.MetricFamily
	deadline time.Time
}

// Gather records ctx's deadline and returns the families.
func (g *deadlineGatherer) Gather(ctx context.Context) ([]*dto.MetricFamily, error) {
	g.deadline, _ = ctx.Deadline()
	return g.families, nil
}

// waitingGatherer is a contextGatherer whose round lasts until its context
// is done, then ends gathering nothing, as a round cut short ends.
type waitingGatherer struct{}

// Gather waits for ctx.
func (waitingGatherer) Gather(ctx context.Context) ([]*dto.MetricFamily, error) {
	<-ctx.Done()
	return nil, nil
}

func TestAScrapeIsGatheredUnderItsLimit(t *testing.T) {
	// A scrape's limit is Prometheus's scrape timeout less the offset, at
	// most the configured longest, which is also the limit when Prometheus
	// sends none.
	tests := []struct {
		name   string
		header string
		limit  time.Duration
	}{
		{"Prometheus's timeout less the offset", "2", 1750 * time.Millisecond},
		{"no header", "", 7 * time.Second},
		{"Prometheus's timeout longer than the longest", "30", 7 * time.Second},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Arrange
				rounds := &deadlineGatherer{}
				handler := handlerFor(rounds, prometheus.NewRegistry(), newScrapeTimeouts(7*time.Second, 250*time.Millisecond), logtest.QuietLogger)
				start := time.Now()

				// Act
				handler.ServeHTTP(httptest.NewRecorder(), scrapeRequest(testCase.header))

				// Assert
				if got := rounds.deadline.Sub(start); got != testCase.limit {
					t.Errorf("the round was gathered under a deadline %v after the scrape began, want %v", got, testCase.limit)
				}
			})
		})
	}
}

// exposed is the metric families of body, a scrape's text exposition, so a
// test reads samples rather than matching text that a HELP line may hold.
func exposed(t *testing.T, body string) map[string]*dto.MetricFamily {
	t.Helper()
	parser := expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(strings.NewReader(body))
	if err != nil {
		t.Fatalf("the scrape does not parse: %v", err)
	}
	return families
}

// keaUp is the kea_up sample of body, a scrape's text exposition, and
// whether body has one.
func keaUp(t *testing.T, body string) (value float64, ok bool) {
	t.Helper()
	family, ok := exposed(t, body)["kea_up"]
	if !ok {
		return 0, false
	}
	return promtest.SumOf([]*dto.MetricFamily{family}, "kea_up"), true
}

func TestAnUnusableHeaderIsLoggedByItsKind(t *testing.T) {
	// A scrape timeout header the exporter cannot use as sent is logged at
	// debug level, by the kind of problem and never by its value.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	handler := handlerFor(&deadlineGatherer{}, prometheus.NewRegistry(), newScrapeTimeouts(time.Minute, 0), logger)

	// Act
	handler.ServeHTTP(httptest.NewRecorder(), scrapeRequest("ten"))

	// Assert
	if logged := records.Values("scrape timeout header not used as sent", "reason"); !slices.Equal(logged, []string{string(issueNotANumber)}) {
		t.Errorf("logged reasons %q, want only %q", logged, issueNotANumber)
	}
}

func TestAUsableHeaderOrNoneIsNotLogged(t *testing.T) {
	// Every Prometheus scrape carries the header, so a handler that logged
	// one it could use, or a scrape without one, would log on every scrape.
	for _, header := range []string{"2", ""} {
		t.Run("header "+header, func(t *testing.T) {
			// Arrange
			logger, records := logtest.CapturingLogger(slog.LevelDebug)
			handler := handlerFor(&deadlineGatherer{}, prometheus.NewRegistry(), newScrapeTimeouts(time.Minute, 0), logger)

			// Act
			handler.ServeHTTP(httptest.NewRecorder(), scrapeRequest(header))

			// Assert
			if logged := records.All(); len(logged) != 0 {
				t.Errorf("logged %+v, want nothing", logged)
			}
		})
	}
}

// deadlineWriter is a ResponseRecorder that also records the write deadline
// set on it.
type deadlineWriter struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

// SetWriteDeadline records deadline.
func (w *deadlineWriter) SetWriteDeadline(deadline time.Time) error {
	w.deadline = deadline
	return nil
}

func TestAResponseMayBeWrittenUntilItsLimitAndAMargin(t *testing.T) {
	// A client that stops reading cannot hold its response open past the
	// scrape's own limit and the time to write the response out.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		handler := handlerFor(&deadlineGatherer{}, prometheus.NewRegistry(), newScrapeTimeouts(7*time.Second, 0), logtest.QuietLogger)
		writer := &deadlineWriter{ResponseRecorder: httptest.NewRecorder()}
		start := time.Now()

		// Act
		handler.ServeHTTP(writer, scrapeRequest("3"))

		// Assert
		if got, want := writer.deadline.Sub(start), 3*time.Second+writeMargin; got != want {
			t.Errorf("write deadline is %v after the scrape began, want %v", got, want)
		}
	})
}

func TestTheLongestResponseIsTheLongestScrapeAndItsWrite(t *testing.T) {
	// The shutdown grace is taken from this, so a grace shorter than the
	// longest scrape and its write would cut off the very response a
	// graceful shutdown exists to deliver.

	// Arrange
	handler := handlerFor(&deadlineGatherer{}, prometheus.NewRegistry(), newScrapeTimeouts(7*time.Second, 0), logtest.QuietLogger)

	// Act
	longest := handler.longestResponse()

	// Assert
	if want := 7*time.Second + writeMargin; longest != want {
		t.Errorf("longestResponse() = %v, want %v", longest, want)
	}
}

func TestAScrapeShowsOnlyWhatItsGathererGathers(t *testing.T) {
	// The handler adds no family of its own, not even the failure counter,
	// so which metrics a scrape shows is decided by its gatherer alone.

	// Arrange
	rounds := &deadlineGatherer{families: gaugeOf(t, "kea_up", 1)}
	handler := handlerFor(rounds, newRegistry(runtimeProbe()), newScrapeTimeouts(time.Minute, 0), logtest.QuietLogger)

	// Act
	response := serve(handler, "/metrics")

	// Assert
	if response.Code != http.StatusOK {
		t.Fatalf("the scrape is answered %d, want 200", response.Code)
	}
	if up, ok := keaUp(t, response.Body.String()); !ok || up != 1 {
		t.Errorf("kea_up = %v (present %v), want the gatherer's 1", up, ok)
	}
	if got := slices.Collect(maps.Keys(exposed(t, response.Body.String()))); !slices.Equal(got, []string{"kea_up"}) {
		t.Errorf("the scrape shows %q, want kea_up alone", got)
	}
}

func TestTheFailureCounterIsShownFromTheFirstScrapeOfItsRegistry(t *testing.T) {
	// An alert on the counter's increase needs it there before the first
	// failure, so the scrape that registers it already shows it.

	// Arrange
	failures := prometheus.NewRegistry()
	handler := handlerFor(immediateGatherer{failures}, failures, newScrapeTimeouts(time.Minute, 0), logtest.QuietLogger)

	// Act
	response := serve(handler, "/metrics")

	// Assert
	if _, ok := exposed(t, response.Body.String())[promhttpErrors]; !ok {
		t.Errorf("the first scrape has no %s", promhttpErrors)
	}
}

func TestAScrapeWhoseClientGoesAwayEndsItsRound(t *testing.T) {
	// A round runs for its scrape alone, so a scrape whose client goes away
	// takes its round with it rather than leave it running against Kea.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		handler := handlerFor(waitingGatherer{}, prometheus.NewRegistry(), newScrapeTimeouts(time.Minute, 0), logtest.QuietLogger)
		ctx, goAway := context.WithCancel(t.Context())
		served := make(chan struct{})
		go func() {
			handler.ServeHTTP(httptest.NewRecorder(), scrapeRequest("").WithContext(ctx))
			close(served)
		}()
		synctest.Wait()

		// Act
		goAway()
		synctest.Wait()

		// Assert
		select {
		case <-served:
		default:
			t.Error("the scrape is still running after its client went away")
		}
	})
}

// failingCollector reports a collection error for its only metric.
type failingCollector struct{ desc *prometheus.Desc }

// Describe sends the collector's only descriptor.
func (f failingCollector) Describe(out chan<- *prometheus.Desc) { out <- f.desc }

// Collect sends a metric that fails to gather.
func (f failingCollector) Collect(out chan<- prometheus.Metric) {
	out <- prometheus.NewInvalidMetric(f.desc, errors.New("collector exploded"))
}

func TestAFailedGatherIsAnsweredCountedAndLogged(t *testing.T) {
	// A failed gather is answered 500 and counted in
	// promhttp_metric_handler_errors_total, so it shows on a dashboard; the
	// counter never says why, and the log is the only place the reason
	// appears.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelInfo)
	own := newRegistry(failingCollector{prometheus.NewDesc("failing", "Always fails.", nil, nil)})
	handler := handlerFor(immediateGatherer{own}, own, newScrapeTimeouts(time.Minute, 0), logger)

	// Act
	response := serve(handler, "/metrics")

	// Assert
	if response.Code != http.StatusInternalServerError {
		t.Errorf("/metrics = %d, want 500 when gathering fails", response.Code)
	}
	gatherError := func(record logtest.Record) bool {
		return record.Level == slog.LevelError && strings.Contains(record.Message, "collector exploded")
	}
	if !slices.ContainsFunc(records.All(), gatherError) {
		t.Errorf("logged %+v, want the gather error at level ERROR", records.All())
	}
	// Gathering own fails by design, through failingCollector; the counter
	// is among the families it still returns.
	families, _ := own.Gather()
	if got := promtest.ValuesByLabel(families, promhttpErrors, "cause"); got["gathering"] != 1 {
		t.Errorf("promhttp_metric_handler_errors_total = %v, want gathering 1", got)
	}
}
