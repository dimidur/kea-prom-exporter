package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/logtest"
)

// Tests for server.go: assembling the HTTP server, routing /metrics to the
// handler it is given, and draining on a signal.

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

// markerHandler answers every request with marker.
type markerHandler struct{ marker string }

// ServeHTTP writes the marker.
func (m markerHandler) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	_, _ = w.Write([]byte(m.marker))
}

func TestTheHTTPServerServesMetricsAndPointsTheRootAtThem(t *testing.T) {
	// /metrics is the whole product, and / is what a person opening the port
	// in a browser sees; it has to say where the metrics are.

	// Arrange
	handler := newHTTPServer(markerHandler{"metrics"}, errorLogFor(logtest.QuietLogger)).Handler

	// Act
	metrics := serve(handler, "/metrics")
	root := serve(handler, "/")

	// Assert
	if metrics.Code != http.StatusOK || metrics.Body.String() != "metrics" {
		t.Errorf("/metrics = %d %q, want 200 from the metrics handler", metrics.Code, metrics.Body)
	}
	if root.Code != http.StatusOK || root.Body.String() != "kea-prom-exporter: see /metrics\n" {
		t.Errorf("/ = %d %q, want 200 pointing at /metrics", root.Code, root.Body)
	}
}

func TestTheHTTPServerBoundsItsConnectionsAndLogsItsErrors(t *testing.T) {
	// Without a header timeout a client can hold a connection open by never
	// finishing its headers. The write deadline is each scrape's own, so
	// the server sets none of its own. The server's own errors (failed
	// accepts, handler panics, TLS handshakes) must reach the configured
	// logger and level.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelError)

	// Act
	server := newHTTPServer(markerHandler{}, errorLogFor(logger))
	server.ErrorLog.Print(serverErrorProbe)

	// Assert
	if server.ReadHeaderTimeout != 5*time.Second {
		t.Errorf("ReadHeaderTimeout = %v, want 5s", server.ReadHeaderTimeout)
	}
	if server.WriteTimeout != 0 {
		t.Errorf("WriteTimeout = %v, want none: each scrape sets its own", server.WriteTimeout)
	}
	assertServerErrorLogged(t, records)
}

// listeningServerOf is the listeningServer server serves through, failing
// the test if it serves through anything else.
func listeningServerOf(t *testing.T, server drainingServer) listeningServer {
	t.Helper()
	served, ok := server.httpServer.(listeningServer)
	if !ok {
		t.Fatalf("the server serves %#v, want an http.Server", server.httpServer)
	}
	return served
}

func TestTheDrainingServerHasItsListenerGraceAndLogger(t *testing.T) {
	// The exporter serves on the listener it is given, a shutdown waits the
	// grace it is given, and the shutdown messages reach the logger that
	// carries --log-level and --log-format.

	// Arrange
	logger := logtest.QuietLogger
	listener := newFakeListener()
	const grace = 6 * time.Second

	// Act
	server := newDrainingServer(markerHandler{"metrics"}, listener, logger, errorLogFor(logger), grace)

	// Assert
	if listeningServerOf(t, server).listener != listener {
		t.Error("the server does not serve on the given listener")
	}
	if server.grace != grace {
		t.Errorf("grace = %v, want %v", server.grace, grace)
	}
	if server.log != logger {
		t.Error("the server does not log to the given logger")
	}
}

func TestTheDrainingServerServesMetricsAndWritesItsErrorsToTheErrorLog(t *testing.T) {
	// /metrics is the handler the server is given, and the server's own
	// errors reach the error log it is given, which carries the configured
	// level and format.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelError)
	served := listeningServerOf(t, newDrainingServer(markerHandler{"metrics"}, newFakeListener(), logger, errorLogFor(logger), time.Second))

	// Act
	metrics := serve(served.Handler, "/metrics").Body.String()
	served.ErrorLog.Print(serverErrorProbe)

	// Assert
	if metrics != "metrics" {
		t.Errorf("/metrics = %q, want the metrics handler's answer", metrics)
	}
	assertServerErrorLogged(t, records)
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
