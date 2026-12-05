// Prometheus exporter for ISC Kea DHCPv4 (Kea 3.x).
//
// On each /metrics scrape the exporter POSTs the control command of each
// part in roundParts to the kea-dhcp4 daemon's HTTP control socket (basic
// auth) and translates the responses into Prometheus metrics.
//
// What it exports is docs/reference/metrics.md; why the metrics are shaped
// that way, including what happens to what Kea reports that the exporter
// cannot read, is docs/explanation/metrics.md.
package main

// The real values of what run takes from outside: the operating system and
// the build.
//
// One reason to change: where the process gets what it takes from outside.

import (
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

func main() { os.Exit(run(os.Args[0], os.Args[1:], osProcess())) }

// osProcess is the process run gets from the operating system and the build.
func osProcess() process {
	return process{
		stdout:        os.Stdout,
		stderr:        os.Stderr,
		lookupEnv:     os.LookupEnv,
		readFile:      os.ReadFile,
		listen:        net.Listen,
		notifyContext: signal.NotifyContext,
		keaTransport:  http.DefaultTransport,
		adoptLogger:   slog.SetDefault,
		build:         buildSource{version: version, revision: revision, readInfo: debug.ReadBuildInfo},
		now:           time.Now,
		runtimeCollectors: []prometheus.Collector{
			collectors.NewGoCollector(),
			collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		},
	}
}
