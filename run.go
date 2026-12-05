package main

// The life of the process, from its command line to its exit code, and the
// server it assembles to serve.
//
// One reason to change: the process lifecycle, from the command line to the
// exit code each outcome maps to. What it takes from outside is declared
// here, as what run needs; main.go supplies the real values.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"syscall"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/kea"
	"github.com/dimidur/kea-prom-exporter/internal/scrape"
	"github.com/prometheus/client_golang/prometheus"
)

// process is the operating-system and build dependencies run takes from its
// caller.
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
	flags, opts := defineFlags(name, proc.stderr, len(roundParts))
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	// Anything after the flags is a mistake, and the flag package stops
	// parsing at the first one, silently dropping every flag after it.
	if flags.NArg() > 0 {
		fmt.Fprintf(proc.stderr, "unexpected argument %q\n", flags.Arg(0))
		flags.Usage()
		return exitUsage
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

// runExporter serves the exporter that opts describe until a shutdown signal,
// and returns the exit code.
func runExporter(opts *options, proc process, logger *slog.Logger, build buildID) int {
	password, err := loadPassword(proc.readFile, opts.keaPasswordFile, opts.keaPassword)
	if err != nil {
		logger.Error("could not load the Kea password", "err", err)
		return exitFailure
	}
	settings := opts.keaSettings(password)
	if err := validateConfig(settings); err != nil {
		logger.Error("invalid configuration", "err", err)
		return exitFailure
	}

	// Signals are taken before the port is bound, so a SIGTERM that arrives
	// once anything can connect starts a graceful shutdown.
	ctx, stop := proc.notifyContext(context.Background(), shutdownSignals...)
	defer stop()
	listener, err := proc.listen("tcp", opts.listen)
	if err != nil {
		logger.Error("could not listen", "addr", opts.listen, "err", err)
		return exitFailure
	}
	logger.Info("listening", "addr", listener.Addr().String())
	report := scrape.SelfReport{Log: logger, Now: proc.now}
	alongside := append([]prometheus.Collector{buildInfoGauge(build)}, proc.runtimeCollectors...)
	server := serverForSettings(settings, listener, proc.keaTransport, logger, report, alongside)

	if err := server.serveUntilSignal(ctx, stop); err != nil {
		logger.Error("http server failed", "err", err)
		return exitFailure
	}
	return exitOK
}

// serverForSettings assembles the server that settings describe, logging to
// log and serving on listener the Kea collector, which reaches Kea through
// transport and reports on its own work through report, and beside it
// alongside.
func serverForSettings(settings kea.Settings, listener net.Listener, transport http.RoundTripper, log *slog.Logger, report scrape.SelfReport, alongside []prometheus.Collector) drainingServer {
	collector := newCollector(kea.NewClient(settings, transport), report)
	reg := newRegistry(collector, alongside)
	return newDrainingServer(reg, listener, log, collector.MaxScrapeDuration(settings.CommandTimeout()))
}

// newRegistry returns the registry that /metrics serves: collector, and the
// collectors alongside it.
func newRegistry(collector prometheus.Collector, alongside []prometheus.Collector) *prometheus.Registry {
	reg := prometheus.NewRegistry()
	reg.MustRegister(collector)
	reg.MustRegister(alongside...)
	return reg
}
