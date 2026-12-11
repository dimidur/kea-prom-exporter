package collect_test

import (
	"encoding/json"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

// Tests for scrapers.go: the scrapers one scrape runs, and the whole scrape
// they make together in a collector.

// scrapersCollector returns a collector that scrapes caller with the
// scrapers NewScrapers builds, logging to log and reading the time from now.
func scrapersCollector(caller collect.Caller, log *slog.Logger, now func() time.Time) *collect.Collector {
	return collect.NewCollector(caller, collect.NewScrapers(now), log, now)
}

func TestNewScrapersSendsStatisticsThenStatus(t *testing.T) {
	// The order is the order of the per-command series and of the log lines
	// of a failed scrape, and each scraper's command is the one Kea is sent.

	// Arrange
	kea := collecttest.HealthyKea(t)
	collector := scrapersCollector(kea, logtest.QuietLogger, clocktest.Stopped)

	// Act
	promtest.CollectAll(collector)

	// Assert
	var sent []string
	for _, call := range kea.Calls() {
		sent = append(sent, call.Command)
	}
	if want := []string{"statistic-get-all", "status-get"}; !slices.Equal(sent, want) {
		t.Errorf("a scrape sent %v, want %v", sent, want)
	}
}

func TestEachScraperCountsWhatItCannotReadInItsOwnGauge(t *testing.T) {
	// An alert on statistics drift watches one gauge and an alert on
	// status-get drift the other, so a scraper counting in the other's
	// gauge, or the two sharing a counter, would page for the wrong one. The
	// pedantic registry also fails a scraper that emits its gauge without
	// describing it.
	tests := []struct {
		command string
		reply   func(t testing.TB) json.RawMessage
		gauge   string
		want    float64
	}{
		{"statistic-get-all", keatest.DriftedStatistics, "kea_exporter_unhandled_statistics", float64(len(keatest.FutureStatistics))},
		{"status-get", func(t testing.TB) json.RawMessage {
			return keatest.DerivedArguments(t, keatest.StatusGet, func(arguments map[string]any) { arguments["dhcp-state"] = "x" })
		}, "kea_exporter_unhandled_status_fields", 1},
	}
	for _, testCase := range tests {
		t.Run(testCase.command, func(t *testing.T) {
			// Arrange
			scrapers := collect.NewScrapers(clocktest.Stopped)
			at := slices.IndexFunc(scrapers, func(scraper collect.Scraper) bool { return scraper.Command() == testCase.command })
			if at < 0 {
				t.Fatalf("NewScrapers built no %s scraper", testCase.command)
			}
			kea := &collecttest.Kea{Replies: map[string]json.RawMessage{testCase.command: testCase.reply(t)}}
			collector := collect.NewScraperCollector(scrapers[at], kea)

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			if got := promtest.SumOf(families, testCase.gauge); got != testCase.want {
				t.Errorf("%s = %v, want %v", testCase.gauge, got, testCase.want)
			}
		})
	}
}

func TestEveryScraperLogsWhatItCannotReadOnce(t *testing.T) {
	// Each scraper logs what it cannot read to the logger its scrape is
	// given, and a key costs one record for the process lifetime, however
	// many scrapes see it, so the log is not flooded.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{
		"statistic-get-all": keatest.DriftedStatistics(t),
		"status-get": keatest.DerivedArguments(t, keatest.StatusGet,
			func(arguments map[string]any) { arguments["dhcp-state"] = "x" }),
	}}
	collector := scrapersCollector(kea, logger, clocktest.Stopped)

	// Act
	promtest.CollectAll(collector)
	promtest.CollectAll(collector)

	// Assert
	statistics := slices.Sorted(slices.Values(collecttest.LoggedUnhandledStatistics(records)))
	if want := slices.Sorted(slices.Values(keatest.FutureStatistics)); !slices.Equal(statistics, want) {
		t.Errorf("the statistics scraper logged %q over two scrapes, want each of %q once", statistics, want)
	}
	if fields := collecttest.LoggedUnhandledStatusFields(records); !slices.Equal(fields, []string{"dhcp-state"}) {
		t.Errorf("the status scraper logged %q over two scrapes, want dhcp-state once", fields)
	}
}

func TestAScraperThatReportsTimesReadsTheClockItIsBuiltWith(t *testing.T) {
	// Kea reports how long ago it started, and the exporter turns that into
	// when by the clock NewScrapers is given; any other clock would put the
	// start wherever that clock reads.

	// Arrange
	at := time.Unix(1_800_000_000, 0)
	var reply struct {
		Uptime int64 `json:"uptime"`
	}
	if err := json.Unmarshal(keatest.Arguments(t, keatest.StatusGet), &reply); err != nil {
		t.Fatalf("read the capture's uptime: %v", err)
	}
	collector := scrapersCollector(collecttest.HealthyKea(t), logtest.QuietLogger, clocktest.At(at).Now)

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got, want := promtest.SumOf(families, "kea_dhcp4_start_time_seconds"), float64(at.Unix()-reply.Uptime); got != want {
		t.Errorf("kea_dhcp4_start_time_seconds = %v, want %v, %d s before the scrapers' clock", got, want, reply.Uptime)
	}
}

func TestAHealthyKeaIsKeaUp(t *testing.T) {
	// kea_up is the metric alerts are built on; against the captured healthy
	// Kea every scraper reads its reply, so it must say 1.

	// Arrange
	collector := scrapersCollector(collecttest.HealthyKea(t), logtest.QuietLogger, clocktest.Stopped)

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
	collector := scrapersCollector(&collecttest.Kea{}, logtest.QuietLogger, clocktest.Stopped)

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
	collector := scrapersCollector(collecttest.HealthyKea(t), logtest.QuietLogger, clocktest.Stopped)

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

func TestAHealthyKeaYieldsAtLeastTodaysMetricCount(t *testing.T) {
	// A scrape of a healthy Kea sends at least as many metrics as it does
	// today, read through the unbuffered channel promtest.CollectAll gives
	// Collect, as a registry's Gather does.

	// Arrange
	collector := scrapersCollector(collecttest.HealthyKea(t), logtest.QuietLogger, clocktest.Stopped)
	// A floor, not an equality: adding metrics is expected, losing them is a
	// regression. emittedToday is what the real captures produce today;
	// raise it when metrics are added, since a floor below today's count
	// silently tolerates losing them.
	const emittedToday = 104

	// Act
	count := len(promtest.CollectAll(collector))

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
	collector := scrapersCollector(kea, logtest.QuietLogger, clocktest.Stopped)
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
	// code keeps colliding relationships apart; otherwise one HA oddity
	// would take the statistics with it.

	// Arrange
	kea := collecttest.HealthyKea(t)
	kea.Replies["status-get"] = keatest.UnnamedRelationships()
	collector := scrapersCollector(kea, logtest.QuietLogger, clocktest.Stopped)

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_addresses_assigned", "subnet"); got["1"] != 23 {
		t.Errorf("kea_dhcp4_addresses_assigned = %v, want subnet 1 at 23 beside the colliding relationships", got)
	}
}
