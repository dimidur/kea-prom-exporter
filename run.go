package main

// The life of the process, from its command line to its exit code.
//
// One reason to change: the process lifecycle, from the command line to the
// exit code each outcome maps to.

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// process is the operating system's and the build's facilities the exporter
// runs on.
type process struct {
	stdout, stderr io.Writer
	lookupEnv      func(key string) (string, bool)
	readFile       func(name string) ([]byte, error)
	listen         func(network, address string) (net.Listener, error)
	notifyContext  func(parent context.Context, signals ...os.Signal) (context.Context, context.CancelFunc)
	keaTransport   http.RoundTripper
	// adoptLogger makes the configured logger the process-wide one, which
	// also routes the log package through it: net/http's client writes
	// there, outside any ErrorLog.
	adoptLogger func(*slog.Logger)
	build       buildSource
	now         func() time.Time
	// runtimeCollectors describe the process itself.
	runtimeCollectors []prometheus.Collector
}

// Exit codes. exitUsage is what the flag package uses for a command line it
// cannot parse.
const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
)

// shutdownSignals are the signals that start a graceful shutdown.
var shutdownSignals = []os.Signal{os.Interrupt, syscall.SIGTERM}

// run is the exporter, from the command line to its exit code. name is the
// program name the usage message starts with, and args the arguments after it.
func run(name string, args []string, proc process) int {
	flags, opts := defineFlags(name, proc.stderr)
	if code, stop := parseCommandLine(flags, args); stop {
		return code
	}

	build := proc.build.resolve()
	if opts.showVersion {
		fmt.Fprintln(proc.stdout, build.versionLine())
		return exitOK
	}
	envProblems := applyEnv(flags, proc.lookupEnv)

	logger, logProblems := newLogger(proc.stderr, opts.logLevel, opts.logFormat)
	proc.adoptLogger(logger)
	// Deferred until the logger exists, and every problem is reported rather
	// than only the last one.
	for _, err := range append(envProblems, logProblems...) {
		logger.Warn("configuration problem", "err", err)
	}
	return runExporter(opts, proc, logger, build)
}

// runExporter serves the exporter that opts describe until a shutdown
// signal, and returns the exit code.
func runExporter(opts *options, proc process, logger *slog.Logger, build buildID) int {
	single, targets, err := opts.keas(proc.readFile)
	if err != nil {
		logger.Error("invalid configuration", "err", err)
		return exitFailure
	}
	collectOptions, err := opts.collectOptions()
	if err != nil {
		logger.Error("invalid configuration", "err", err)
		return exitFailure
	}

	// Signals are taken before the port is bound, so a SIGTERM that arrives
	// once anything can connect starts a graceful shutdown.
	ctx, stop := proc.notifyContext(context.Background(), shutdownSignals...)
	defer stop()
	listener, err := proc.listen("tcp", opts.listen)
	if err != nil {
		logger.Error("could not listen", "err", listenFailure(err))
		return exitFailure
	}
	logger.Info("listening", "addr", listener.Addr().String())
	paths := endpoints{
		exports:   collectOptions,
		transport: proc.keaTransport,
		now:       proc.now,
		timeouts:  opts.scrapeTimeouts(),
		own:       newRegistry(append([]prometheus.Collector{buildInfoGauge(build)}, proc.runtimeCollectors...)...),
		log:       logger,
	}
	metrics := paths.metrics(single)
	httpServer := newHTTPServer(metrics, paths.probe(targets), errorLogFor(logger))
	server := newDrainingServer(httpServer, listener, logger, metrics.longestResponse())

	if err := server.serveUntilSignal(ctx, stop); err != nil {
		logger.Error("http server failed", "err", err)
		return exitFailure
	}
	return exitOK
}

// newRegistry returns a registry holding collectors.
func newRegistry(collectors ...prometheus.Collector) *prometheus.Registry {
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors...)
	return reg
}
