package main

import (
	"encoding/json"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/dimidur/kea-prom-exporter/internal/stats/statstest"
	"github.com/dimidur/kea-prom-exporter/internal/status/statustest"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

// Tests for round.go: the scrapers a scrape round is made of, and the round
// they make together.

func TestTheRoundSendsStatisticsThenStatus(t *testing.T) {
	// The order is the order of the per-command series and of the log lines
	// of a failed scrape, and each scraper's command is the one Kea is sent.

	// Arrange
	kea := healthyKea(t)
	want := []string{"statistic-get-all", "status-get"}

	// Act
	promtest.CollectAll(newCollector(kea, logtest.QuietLogger, clocktest.Stopped))

	// Assert
	var sent []string
	for _, call := range kea.Calls() {
		sent = append(sent, call.Command)
	}
	if !slices.Equal(sent, want) {
		t.Errorf("a scrape sent %v, want %v", sent, want)
	}
}

func TestEveryScraperLogsToTheRoundsLogger(t *testing.T) {
	// Each scraper logs what it cannot read to the logger the round is built
	// with, the one --log-level and --log-format configure; any other logger
	// would ignore both.

	// Arrange
	logger, logs := logtest.CapturingLogger(slog.LevelDebug)
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{
		"statistic-get-all": keatest.DriftedStatistics(t),
		"status-get": keatest.DerivedArguments(t, keatest.StatusGet,
			func(arguments map[string]any) { arguments["dhcp-state"] = "x" }),
	}}

	// Act
	promtest.CollectAll(newCollector(kea, logger, clocktest.Stopped))

	// Assert
	statistics := slices.Sorted(slices.Values(statstest.LoggedUnhandled(logs.String())))
	if want := slices.Sorted(slices.Values(keatest.FutureStatistics)); !slices.Equal(statistics, want) {
		t.Errorf("the statistics scraper logged %q to the round's logger, want %q", statistics, want)
	}
	if fields := statustest.LoggedUnhandled(logs.String()); !slices.Equal(fields, []string{"dhcp-state"}) {
		t.Errorf("the status scraper logged %q to the round's logger, want dhcp-state", fields)
	}
}

func TestAScraperThatReportsTimesReadsTheRoundsClock(t *testing.T) {
	// Kea reports how long ago it started, and the exporter turns that into
	// when by the clock the round is built with; any other clock would put
	// the start wherever that clock reads.

	// Arrange
	at := time.Unix(1_800_000_000, 0)
	var reply struct {
		Uptime int64 `json:"uptime"`
	}
	if err := json.Unmarshal(keatest.Arguments(t, keatest.StatusGet), &reply); err != nil {
		t.Fatalf("read the capture's uptime: %v", err)
	}
	collector := newCollector(healthyKea(t), logtest.QuietLogger, clocktest.At(at).Now)

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got, want := promtest.SumOf(families, "kea_dhcp4_start_time_seconds"), float64(at.Unix()-reply.Uptime); got != want {
		t.Errorf("kea_dhcp4_start_time_seconds = %v, want %v, %d s before the round's clock", got, want, reply.Uptime)
	}
}

func TestAHealthyKeaIsKeaUp(t *testing.T) {
	// kea_up is the metric alerts are built on; against the captured healthy
	// Kea every scraper reads its reply, so it must say 1.

	// Arrange
	collector := newCollector(healthyKea(t), logtest.QuietLogger, clocktest.Stopped)

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.SumOf(families, "kea_up"); got != 1 {
		t.Errorf("kea_up = %v, want 1 when every command succeeds", got)
	}
}

func TestAnUnreachableKeaReportsDownRatherThanFailing(t *testing.T) {
	// A dead control socket must produce kea_up 0, not a panic and not an
	// empty scrape: "down" has to be observable.

	// Arrange
	collector := newCollector(&collecttest.Kea{}, logtest.QuietLogger, clocktest.Stopped)

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.SumOf(families, "kea_up"); got != 0 || len(families) == 0 {
		t.Errorf("kea_up = %v over %d families, want 0 when the control socket errors", got, len(families))
	}
}

func TestMetricNamesSatisfyPromlint(t *testing.T) {
	// Catches convention breaches automatically, such as a gauge carrying the
	// _total suffix, which is reserved for counters.

	// Arrange
	collector := newCollector(healthyKea(t), logtest.QuietLogger, clocktest.Stopped)

	// Act
	problems, err := testutil.CollectAndLint(collector)
	if err != nil {
		t.Fatalf("lint: %v", err)
	}

	// Assert
	for _, problem := range problems {
		t.Errorf("promlint: %s: %s", problem.Metric, problem.Text)
	}
}

func TestCollectDoesNotDependOnAChannelBuffer(t *testing.T) {
	// Collect must complete against an UNBUFFERED channel, which is what a
	// registry Gather gives it. This builds the channel itself rather than
	// calling promtest.CollectAll: routing through the helper under test cannot
	// demonstrate anything about the helper.

	// Arrange
	collector := newCollector(healthyKea(t), logtest.QuietLogger, clocktest.Stopped)
	// A floor, not an equality: adding metrics is expected, losing them is a
	// regression. emittedToday is what the real captures produce today;
	// raise it when metrics are added, since a floor below today's count
	// silently tolerates losing them.
	const emittedToday = 54
	metrics := make(chan prometheus.Metric)
	done := make(chan int, 1)
	go func() {
		count := 0
		for range metrics {
			count++
		}
		done <- count
	}()

	// Act
	collector.Collect(metrics)
	close(metrics)
	count := receive(t, done, "Collect to complete against an unbuffered channel")

	// Assert
	if count < emittedToday {
		t.Errorf("collector emitted %d metrics, want at least %d", count, emittedToday)
	}
}

func TestConcurrentScrapesAreRaceFree(t *testing.T) {
	// Prometheus may call Collect concurrently when scrapes overlap, so every
	// scraper's state must be safe under that. Statistics the exporter does not
	// know make every scrape note unmapped keys, and a failing status-get
	// makes every scrape count an error, so an unsynchronised write to either
	// is what `go test -race` flags here, and a lost or doubled note shows in
	// the count.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"statistic-get-all": keatest.DriftedStatistics(t)}}
	collector := newCollector(kea, logtest.QuietLogger, clocktest.Stopped)
	const scrapes = 8

	// Act
	var running sync.WaitGroup
	for range scrapes {
		running.Go(func() { promtest.CollectAll(collector) })
	}
	running.Wait()

	// Assert
	if got := promtest.SumGathered(t, collector, "kea_exporter_unhandled_statistics"); got != float64(len(keatest.FutureStatistics)) {
		t.Errorf("kea_exporter_unhandled_statistics = %v after %d concurrent scrapes, want %d", got, scrapes, len(keatest.FutureStatistics))
	}
}

func TestAnHALabelCollisionDoesNotCostTheStatistics(t *testing.T) {
	// A registry fails a whole scrape on a duplicate series, so the HA
	// package keeps colliding relationships apart; otherwise one HA oddity
	// would take the statistics with it. Kea refuses a configuration that
	// produces this input, but it is defended against anyway
	// (docs/explanation/metrics.md, "Defensive choices").

	// Arrange: two unnamed relationships, which arrive at the same labels.
	kea := healthyKea(t)
	kea.Replies["status-get"] = json.RawMessage(`{"high-availability":[
	  {"ha-mode":"hot-standby","ha-servers":{"local":{"role":"primary","state":"hot-standby"},
	   "remote":{"age":1,"communication-interrupted":false,"in-touch":true}}},
	  {"ha-mode":"hot-standby","ha-servers":{"local":{"role":"primary","state":"waiting"},
	   "remote":{"age":2,"communication-interrupted":false,"in-touch":true}}}]}`)
	collector := newCollector(kea, logtest.QuietLogger, clocktest.Stopped)

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_addresses_assigned", "subnet"); got["1"] != 23 {
		t.Errorf("kea_dhcp4_addresses_assigned = %v, want subnet 1 at 23 beside the colliding relationships", got)
	}
}
