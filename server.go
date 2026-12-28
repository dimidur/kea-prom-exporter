package main

// Assembling the HTTP server and draining it on a signal. What /metrics and
// /probe serve is endpoints.go.
//
// One reason to change: how the exporter serves and shuts down.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// readHeaderTimeout bounds how long a client may take to send its request
// headers. Without it a connection that never finishes them is held open
// indefinitely; a scraper sends its headers at once, so seconds are ample.
const readHeaderTimeout = 5 * time.Second

// newHTTPServer returns the HTTP server: /metrics is served by metrics and
// /probe by probe, and the server's own errors are logged to errorLog. It sets
// no write timeout: each scrape's response sets its own, from its limit.
func newHTTPServer(metrics, probe http.Handler, errorLog *log.Logger) *http.Server {
	mux := http.NewServeMux()
	mux.Handle("/metrics", metrics)
	mux.Handle("/probe", probe)
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "kea-prom-exporter: see /metrics, and /probe?target=<name> for each Kea of --targets-file")
	})

	return &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: readHeaderTimeout,
		ErrorLog:          errorLog,
	}
}

// httpServer serves until shut down, and shuts down within a context's
// deadline.
type httpServer interface {
	Serve() error
	Shutdown(ctx context.Context) error
}

// listeningServer is an *http.Server and the listener it serves on.
type listeningServer struct {
	*http.Server
	listener net.Listener
}

// Serve serves on the server's own listener.
func (s listeningServer) Serve() error { return s.Server.Serve(s.listener) }

// drainingServer is a server ready to serve, how long a shutdown waits for
// the requests it is serving, and where both log.
type drainingServer struct {
	httpServer httpServer
	grace      time.Duration
	log        *slog.Logger
}

// newDrainingServer returns a drainingServer serving server on listener and
// logging to logger. A shutdown waits grace for the requests in flight.
func newDrainingServer(server *http.Server, listener net.Listener, logger *slog.Logger, grace time.Duration) drainingServer {
	return drainingServer{
		httpServer: listeningServer{Server: server, listener: listener},
		grace:      grace,
		log:        logger,
	}
}

// serveUntilSignal serves until ctx is cancelled, then drains the server
// within the grace.
//
// releaseSignals restores default signal handling once shutdown has begun, so
// an impatient second SIGTERM kills the process immediately instead of being
// swallowed. It returns only after Serve has: net/http's Serve returns as soon
// as Shutdown closes the listener, before in-flight requests drain.
func (s drainingServer) serveUntilSignal(ctx context.Context, releaseSignals func()) error {
	serveErr := make(chan error)
	go func() {
		err := s.httpServer.Serve()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serveErr <- err
	}()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
		releaseSignals()
		s.log.Info("shutting down", "grace", s.grace)
		shutdownCtx, cancel := context.WithTimeout(context.Background(), s.grace)
		defer cancel()
		shutdownErr := s.httpServer.Shutdown(shutdownCtx)
		graceExpired, err := shutdownOutcome(<-serveErr, shutdownErr)
		if graceExpired {
			s.log.Warn("shutdown grace expired with requests still in flight", "grace", s.grace)
		}
		return err
	}
}

// shutdownOutcome is what a shutdown returns, given what Serve returned and
// what Shutdown did, and whether the grace expired.
//
// A server that failed as the signal arrived has still failed. The grace
// expiring is the designed outcome of a grace period, not a process failure:
// exiting non-zero then would make every `docker stop` of a busy exporter look
// like a crash.
func shutdownOutcome(served, shutdownErr error) (graceExpired bool, err error) {
	if served != nil {
		return false, served
	}
	if errors.Is(shutdownErr, context.DeadlineExceeded) {
		return true, nil
	}
	return false, shutdownErr
}
