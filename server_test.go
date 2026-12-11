package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for server.go: assembling the metrics server, serving /metrics and
// draining on a signal.

// errShutdownFailed is a shutdown that fails to close its listener.
var errShutdownFailed = errors.New("close listener: bad file descriptor")

// signalledContext returns a context whose shutdown signal has already
// arrived.
func signalledContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	return ctx
}

func TestTheHTTPServerServesTheRegistry(t *testing.T) {
	// /metrics is the whole product, and / is what a person opening the port
	// in a browser sees; it has to say where the metrics are. The handler
	// registers its own error counter on the registry it serves.

	// Arrange
	reg := prometheus.NewRegistry()
	reg.MustRegister(prometheus.NewCounter(prometheus.CounterOpts{Name: "marker_total", Help: "Marker."}))
	handler := newHTTPServer(reg, logtest.QuietLogger, time.Minute).Handler

	// Act
	metrics := serve(handler, "/metrics")
	root := serve(handler, "/")

	// Assert
	if metrics.Code != http.StatusOK || !strings.Contains(metrics.Body.String(), "marker_total 0") {
		t.Errorf("/metrics = %d %q, want 200 with the registry's metrics", metrics.Code, metrics.Body)
	}
	if !strings.Contains(metrics.Body.String(), "promhttp_metric_handler_errors_total") {
		t.Errorf("/metrics = %q, want the handler's error counter on the served registry", metrics.Body)
	}
	if root.Code != http.StatusOK || root.Body.String() != "kea-prom-exporter: see /metrics\n" {
		t.Errorf("/ = %d %q, want 200 pointing at /metrics", root.Code, root.Body)
	}
}

// stalledWriter is a ResponseWriter whose first Write announces itself on
// writing and then waits for release, holding its response open.
type stalledWriter struct {
	header           http.Header
	writing, release chan struct{}
	stalled          bool
}

// Header is the response's header.
func (w *stalledWriter) Header() http.Header { return w.header }

// WriteHeader accepts any status.
func (w *stalledWriter) WriteHeader(int) {}

// Write stalls on the first call as described on stalledWriter.
func (w *stalledWriter) Write(body []byte) (int, error) {
	if !w.stalled {
		w.stalled = true
		close(w.writing)
		<-w.release
	}
	return len(body), nil
}

func TestConcurrentScrapesShareOneCollection(t *testing.T) {
	// Every collection is a scrape round sent to a daemon that is also
	// answering DHCP, so a scrape arriving while another is still in flight
	// must share its collection rather than drive a round of its own. A
	// response that is still being written keeps its collection shared, so
	// a second scrape arriving then needs no timing to overlap the first.

	// Arrange
	var collections atomic.Int32
	reg := prometheus.NewRegistry()
	reg.MustRegister(countingCollector{prometheus.NewDesc("counted", "Counted.", nil, nil), &collections})
	handler := newHTTPServer(reg, logtest.QuietLogger, time.Minute).Handler
	first := &stalledWriter{header: http.Header{}, writing: make(chan struct{}), release: make(chan struct{})}
	firstDone := make(chan struct{})
	go func() {
		defer close(firstDone)
		handler.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	}()
	receive(t, first.writing, "the first scrape to start writing")

	// Act
	second := serve(handler, "/metrics")
	close(first.release)
	receive(t, firstDone, "the first scrape to finish")

	// Assert
	if got := collections.Load(); got != 1 {
		t.Errorf("collections = %d for two overlapping scrapes, want 1 shared", got)
	}
	if second.Code != http.StatusOK {
		t.Errorf("second scrape = %d, want 200 from the shared collection", second.Code)
	}
}

func TestTheHTTPServerBoundsItsConnectionsAndLogsItsErrors(t *testing.T) {
	// Without a header timeout a client can hold a connection open by never
	// finishing its headers. Without a write timeout a client that never
	// reads holds its response open, and with it the shared collection later
	// scrapers join. The server's own errors (failed accepts, handler panics,
	// TLS handshakes) must reach the configured logger and level.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelError)
	const writeTimeout = 7 * time.Second

	// Act
	server := newHTTPServer(prometheus.NewRegistry(), logger, writeTimeout)
	server.ErrorLog.Print(serverErrorProbe)

	// Assert
	if server.ReadHeaderTimeout != 5*time.Second {
		t.Errorf("ReadHeaderTimeout = %v, want 5s", server.ReadHeaderTimeout)
	}
	if server.WriteTimeout != writeTimeout {
		t.Errorf("WriteTimeout = %v, want the %v given", server.WriteTimeout, writeTimeout)
	}
	assertServerErrorLogged(t, records)
}

// failingCollector reports a collection error for its only metric.
type failingCollector struct{ desc *prometheus.Desc }

// Describe sends the collector's only descriptor.
func (f failingCollector) Describe(out chan<- *prometheus.Desc) { out <- f.desc }

// Collect sends a metric that fails to gather.
func (f failingCollector) Collect(out chan<- prometheus.Metric) {
	out <- prometheus.NewInvalidMetric(f.desc, errors.New("collector exploded"))
}

func TestTheHTTPServerLogsWhyAScrapeFailed(t *testing.T) {
	// promhttp_metric_handler_errors_total counts failed scrapes but never
	// says why; the log is the only place the reason appears.

	// Arrange
	reg := prometheus.NewRegistry()
	reg.MustRegister(failingCollector{prometheus.NewDesc("failing", "Always fails.", nil, nil)})
	logger, records := logtest.CapturingLogger(slog.LevelInfo)
	handler := newHTTPServer(reg, logger, time.Minute).Handler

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
}

func TestShutdownGraceOutlastsTheSlowestScrape(t *testing.T) {
	// A grace shorter than the slowest scrape cuts off the very response that
	// graceful shutdown exists to deliver; the extra second is for writing the
	// response out.
	tests := []struct {
		slowest time.Duration
		want    time.Duration
	}{
		{0, time.Second},
		{time.Second, 2 * time.Second},
		{10 * time.Second, 11 * time.Second},
		{time.Minute, 61 * time.Second},
	}
	for _, testCase := range tests {
		t.Run(testCase.slowest.String(), func(t *testing.T) {
			// Arrange
			scrape := testCase.slowest

			// Act
			grace := shutdownGrace(scrape)

			// Assert
			if grace != testCase.want {
				t.Errorf("shutdownGrace(%v) = %v, want %v", scrape, grace, testCase.want)
			}
		})
	}
}

func TestAResponseIsBoundedByTheShutdownGrace(t *testing.T) {
	// A shutdown waits the slowest scrape plus a second, and a response may
	// take the same span: shorter cuts off a legitimate scrape, longer lets a
	// client that stops reading hold the shared collection open.

	// Arrange
	listener := newFakeListener()
	const slowestScrape = 6 * time.Second
	const wantSpan = 7 * time.Second

	// Act
	server := newDrainingServer(prometheus.NewRegistry(), listener, logtest.QuietLogger, slowestScrape)

	// Assert
	served, ok := server.httpServer.(listeningServer)
	if !ok || served.listener != listener {
		t.Fatalf("the server serves %#v, want an http.Server on the given listener", server.httpServer)
	}
	if server.grace != wantSpan || served.WriteTimeout != wantSpan {
		t.Errorf("grace %v and write timeout %v, want both %v", server.grace, served.WriteTimeout, wantSpan)
	}
	if server.log != logtest.QuietLogger {
		t.Error("the server does not log to the given logger")
	}
}

func TestServeUntilSignalReturnsWhatServeFailedWith(t *testing.T) {
	// A server that stops on its own before any signal is a failure the
	// process must exit on, except for the server having been closed, which is
	// how a shutdown ends.
	tests := []struct {
		name        string
		serveResult error
		want        error
	}{
		{"a serve error is returned", errAcceptFailed, errAcceptFailed},
		{"a closed server is not an error", http.ErrServerClosed, nil},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			srv := newFakeServer()
			srv.serveResult = testCase.serveResult
			server := drainingServer{httpServer: srv, grace: time.Second, log: logtest.QuietLogger}

			// Act
			err := server.serveUntilSignal(t.Context(), func() {})

			// Assert
			if !errors.Is(err, testCase.want) {
				t.Errorf("serveUntilSignal = %v, want %v", err, testCase.want)
			}
			if srv.shutdownCalled {
				t.Error("Shutdown was called although no signal arrived")
			}
		})
	}
}

func TestServeUntilSignalShutsDownWithinTheGrace(t *testing.T) {
	// On a signal, default signal handling is restored so an impatient second
	// SIGTERM kills the process, and the server gets the grace from now to
	// drain, on a context of its own rather than the cancelled one. Serve has
	// returned by the time serveUntilSignal does, so nothing is left running.

	// Arrange
	srv := newFakeServer()
	logger, records := logtest.CapturingLogger(slog.LevelInfo)
	const grace = time.Minute
	server := drainingServer{httpServer: srv, grace: grace, log: logger}
	ctx := signalledContext(t)
	var released bool
	before := time.Now()

	// Act
	err := server.serveUntilSignal(ctx, func() { released = true })
	after := time.Now()

	// Assert
	if err != nil {
		t.Errorf("serveUntilSignal = %v, want nil on a clean shutdown", err)
	}
	if !released {
		t.Error("default signal handling was not restored; a second SIGTERM would be swallowed")
	}
	if !srv.shutdownHadDeadline || srv.shutdownCtxErr != nil {
		t.Fatalf("Shutdown context had deadline %v and error %v, want a live context with a deadline",
			srv.shutdownHadDeadline, srv.shutdownCtxErr)
	}
	if srv.shutdownDeadline.Before(before.Add(grace)) || srv.shutdownDeadline.After(after.Add(grace)) {
		t.Errorf("Shutdown deadline %v is not the grace %v from the signal", srv.shutdownDeadline, grace)
	}
	if !records.Has(slog.LevelInfo, "shutting down", slog.Duration("grace", grace)) {
		t.Errorf("logged %+v, want the shutdown and its grace on the given logger", records.All())
	}
	if !srv.serveReturned {
		t.Error("serveUntilSignal returned while Serve was still running")
	}
}

func TestServeUntilSignalReturnsAServeFailureThatMetTheSignal(t *testing.T) {
	// A server that fails as the signal arrives has still failed; the
	// shutdown must not swallow it and let the process exit 0. The fake fails
	// only once shutdown begins, so the signal is always seen first.

	// Arrange
	srv := newFakeServer()
	srv.serveResultAtShutdown = errAcceptFailed
	server := drainingServer{httpServer: srv, grace: time.Second, log: logtest.QuietLogger}
	ctx := signalledContext(t)

	// Act
	err := server.serveUntilSignal(ctx, func() {})

	// Assert
	if !errors.Is(err, errAcceptFailed) {
		t.Errorf("serveUntilSignal = %v, want %v", err, errAcceptFailed)
	}
}

func TestAnExpiredGraceIsNotAFailedShutdown(t *testing.T) {
	// A server that failed as the signal arrived has still failed, whatever
	// the shutdown did. The grace expiring is the designed outcome of a grace
	// period, so it is reported as expired rather than as a failure, and any
	// other shutdown failure is returned.
	tests := []struct {
		name             string
		served, shutdown error
		wantExpired      bool
		want             error
	}{
		{"a clean shutdown", nil, nil, false, nil},
		{"the grace expiring", nil, context.DeadlineExceeded, true, nil},
		{"any other shutdown failure", nil, errShutdownFailed, false, errShutdownFailed},
		{"a serve failure", errAcceptFailed, nil, false, errAcceptFailed},
		{"a serve failure as the grace expires", errAcceptFailed, context.DeadlineExceeded, false, errAcceptFailed},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			served, shutdown := testCase.served, testCase.shutdown

			// Act
			expired, err := shutdownOutcome(served, shutdown)

			// Assert
			if expired != testCase.wantExpired || !errors.Is(err, testCase.want) {
				t.Errorf("shutdownOutcome(%v, %v) = %v, %v; want %v, %v", served, shutdown, expired, err, testCase.wantExpired, testCase.want)
			}
		})
	}
}

func TestServingEndsCleanWhenOnlyTheGraceExpired(t *testing.T) {
	// The grace expiring is the designed outcome of a grace period, not a
	// process failure: an error there would make every `docker stop` of a busy
	// exporter exit non-zero and look like a crash. It is still worth a
	// warning. Any other shutdown failure is returned.
	tests := []struct {
		name           string
		shutdownResult error
		want           error
		wantWarning    bool
	}{
		{"a clean shutdown", nil, nil, false},
		{"the grace expiring", context.DeadlineExceeded, nil, true},
		{"any other failure", errShutdownFailed, errShutdownFailed, false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			srv := newFakeServer()
			srv.shutdownResult = testCase.shutdownResult
			logger, records := logtest.CapturingLogger(slog.LevelInfo)
			server := drainingServer{httpServer: srv, grace: time.Second, log: logger}
			ctx := signalledContext(t)

			// Act
			err := server.serveUntilSignal(ctx, func() {})

			// Assert
			if !errors.Is(err, testCase.want) {
				t.Errorf("serveUntilSignal = %v, want %v", err, testCase.want)
			}
			warned := records.Has(slog.LevelWarn, "shutdown grace expired with requests still in flight",
				slog.Duration("grace", time.Second))
			if warned != testCase.wantWarning {
				t.Errorf("grace-expired warning logged = %v, want %v; logged %+v", warned, testCase.wantWarning, records.All())
			}
		})
	}
}

func TestTheMetricsServerServesOnTheListenerAndLogsToTheGivenLogger(t *testing.T) {
	// The exporter serves on the listener it is given, and the server's own
	// errors (failed accepts, handler panics) and the shutdown messages must
	// reach the logger that carries --log-level and --log-format; anywhere
	// else they ignore both. The other collectors it is given are on
	// /metrics.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelError)
	listener := newFakeListener()
	settings := kea.Settings{Service: supportedService, Timeout: 3 * time.Second}
	collector := keaCollector(kea.NewClient(settings, keatest.StubTransport{Err: keatest.ErrNoKea}), logger, clocktest.Stopped)

	// Act
	server := newMetricsServer(settings.CommandTimeout(), collector, []prometheus.Collector{runtimeProbe()}, listener, logger)
	served, ok := server.httpServer.(listeningServer)
	if !ok {
		t.Fatalf("the server serves %#v, want an http.Server", server.httpServer)
	}
	metrics := serve(served.Handler, "/metrics").Body.String()
	served.ErrorLog.Print(serverErrorProbe)

	// Assert
	if served.listener != listener {
		t.Error("the server does not serve on the given listener")
	}
	if server.log != logger {
		t.Error("the server does not log to the given logger")
	}
	if !strings.Contains(metrics, runtimeProbeSample) {
		t.Errorf("/metrics = %q, want the runtime collectors' %s", metrics, runtimeProbeSample)
	}
	assertServerErrorLogged(t, records)
}

func TestTheShutdownGraceCoversEveryCommandAtItsTimeout(t *testing.T) {
	// A shutdown waits for the slowest scrape a round allows, every command
	// running to its timeout, plus a second to write it out.

	// Arrange
	const commandTimeout = 3 * time.Second
	collector := keaCollector(nil, logtest.QuietLogger, clocktest.Stopped)
	want := time.Duration(commandsPerScrape)*commandTimeout + time.Second

	// Act
	server := newMetricsServer(commandTimeout, collector, nil, newFakeListener(), logtest.QuietLogger)

	// Assert
	if server.grace != want {
		t.Errorf("grace = %v, want %v", server.grace, want)
	}
}

func TestTheRegistryHoldsTheKeaCollectorAndTheExportersOwn(t *testing.T) {
	// The registry is everything /metrics shows. A collector left out of it
	// is a whole family of metrics that silently stops existing. Registering
	// a second copy of each is refused exactly when the first is there, and
	// only describes the collectors, so nothing is collected.

	// Arrange
	copies := []struct {
		name      string
		collector prometheus.Collector
	}{
		{"kea", keaCollector(&collecttest.Kea{}, logtest.QuietLogger, clocktest.Stopped)},
		{"build info", buildInfoGauge(testBuild)},
		{"runtime", runtimeProbe()},
	}

	// Act
	reg := newRegistry(keaCollector(&collecttest.Kea{}, logtest.QuietLogger, clocktest.Stopped),
		[]prometheus.Collector{buildInfoGauge(testBuild), runtimeProbe()})

	// Assert
	for _, second := range copies {
		assertAlreadyRegistered(t, reg, second.name, second.collector)
	}
}
