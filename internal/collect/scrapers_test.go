package collect_test

import (
	"encoding/json"
	"log/slog"
	"maps"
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
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	dto "github.com/prometheus/client_model/go"
)

// Tests for scrapers.go: the scrapers one scrape runs, and the whole scrape
// they make together in a round.

// gatherRound returns what one round of runner yields under t's context,
// failing the test if the round cannot be gathered.
func gatherRound(t *testing.T, runner *collect.RoundRunner) []*dto.MetricFamily {
	t.Helper()
	families, err := runner.Gather(t.Context())
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	return families
}

func TestARoundSendsStatisticsThenStatus(t *testing.T) {
	// The order is that of the log lines of a failed scrape, and each
	// scraper's command is the one Kea is sent.

	// Arrange
	kea := collecttest.HealthyKea(t)
	runner := collect.NewRoundRunner(kea, collect.Options{}, logtest.QuietLogger, clocktest.Stopped)

	// Act
	gatherRound(t, runner)

	// Assert
	sent := kea.Commands()
	if want := []string{"statistic-get-all", "status-get"}; !slices.Equal(sent, want) {
		t.Errorf("a scrape sent %v, want %v", sent, want)
	}
}

func TestEveryLeaseExportSendsItsCommandsInOneOrderOfImportance(t *testing.T) {
	// A round sends its commands in one order of importance, whichever leases
	// it exports: the statistics, then status-get, the health and HA state
	// alerts are built on, then subnet identity, then the lease pages, which
	// take whatever time is left. Were the active export to send the subnet
	// commands first, a slow subnet read would eat into the time status-get
	// has, and with it the HA list that picks the round's leases.
	tests := []struct {
		name   string
		leases string
	}{
		{"the all lease export", "all"},
		{"the active lease export", "active"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := collecttest.HealthyKea(t)
			kea.Replies["list-commands"] = keatest.Arguments(t, keatest.ListCommands321)
			kea.Replies["subnet4-list"] = keatest.Arguments(t, keatest.Subnet4List321)
			kea.Replies["lease4-get-page"] = keatest.Arguments(t, keatest.Lease4GetPageEmpty321)
			var leases collect.LeaseExport
			if err := leases.UnmarshalText([]byte(testCase.leases)); err != nil {
				t.Fatalf("set the lease export %q: %v", testCase.leases, err)
			}
			options := collect.Options{
				Subnets: collect.SubnetOptions{Export: true, RefreshInterval: time.Minute},
				Leases:  collect.LeaseOptions{Export: leases, RefreshInterval: time.Minute, PageSize: 2},
			}
			runner := collect.NewRoundRunner(kea, options, logtest.QuietLogger, clocktest.Stopped)

			// Act
			gatherRound(t, runner)

			// Assert
			want := []string{"statistic-get-all", "status-get", "list-commands", "subnet4-list", "lease4-get-page"}
			if sent := kea.Commands(); !slices.Equal(sent, want) {
				t.Errorf("a scrape sent %v, want %v", sent, want)
			}
		})
	}
}

// driftedKea returns a Kea whose replies each hold something the exporter
// cannot read: the statistics of a newer Kea, and a dhcp-state that is not
// an object.
func driftedKea(t *testing.T) *collecttest.Kea {
	t.Helper()
	return &collecttest.Kea{Replies: map[string]json.RawMessage{
		"statistic-get-all": keatest.DriftedStatistics(t),
		"status-get": keatest.DerivedArguments(t, keatest.StatusGet,
			func(arguments map[string]any) { arguments["dhcp-state"] = "x" }),
	}}
}

func TestEachScraperCountsWhatItCannotReadInItsOwnGauge(t *testing.T) {
	// An alert on statistics drift watches one gauge and an alert on
	// status-get drift the other, so a scraper counting in the other's
	// gauge, or the two sharing a counter, would page for the wrong one.

	// Arrange
	runner := collect.NewRoundRunner(driftedKea(t), collect.Options{}, logtest.QuietLogger, clocktest.Stopped)

	// Act
	families := gatherRound(t, runner)

	// Assert
	want := map[string]float64{
		"kea_exporter_unhandled_statistics":    float64(len(keatest.FutureStatistics)),
		"kea_exporter_unhandled_status_fields": 1,
	}
	for gauge, count := range want {
		if got := promtest.SumOf(families, gauge); got != count {
			t.Errorf("%s = %v, want %v", gauge, got, count)
		}
	}
}

func TestEveryScraperLogsWhatItCannotReadOnce(t *testing.T) {
	// Each scraper logs what it cannot read to the logger its scrape is
	// given, and a key costs one record for the process lifetime, however
	// many scrapes see it, so the log is not flooded.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	runner := collect.NewRoundRunner(driftedKea(t), collect.Options{}, logger, clocktest.Stopped)

	// Act
	gatherRound(t, runner)
	gatherRound(t, runner)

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
	// when by the clock the round runner is given; any other clock would put
	// the start wherever that clock reads.

	// Arrange
	at := time.Unix(1_800_000_000, 0)
	var reply struct {
		Uptime int64 `json:"uptime"`
	}
	if err := json.Unmarshal(keatest.Arguments(t, keatest.StatusGet), &reply); err != nil {
		t.Fatalf("read the capture's uptime: %v", err)
	}
	runner := collect.NewRoundRunner(collecttest.HealthyKea(t), collect.Options{}, logtest.QuietLogger, clocktest.At(at).Now)

	// Act
	families := gatherRound(t, runner)

	// Assert
	if got, want := promtest.SumOf(families, "kea_dhcp4_start_time_seconds"), float64(at.Unix()-reply.Uptime); got != want {
		t.Errorf("kea_dhcp4_start_time_seconds = %v, want %v, %d s before the scrapers' clock", got, want, reply.Uptime)
	}
}

func TestAHealthyKeaIsKeaUp(t *testing.T) {
	// kea_up is the metric alerts are built on; against the captured healthy
	// Kea every scraper reads its reply, so it must say 1.

	// Arrange
	runner := collect.NewRoundRunner(collecttest.HealthyKea(t), collect.Options{}, logtest.QuietLogger, clocktest.Stopped)

	// Act
	families := gatherRound(t, runner)

	// Assert
	if got := promtest.SumOf(families, "kea_up"); got != 1 {
		t.Errorf("kea_up = %v, want 1 when every command succeeds", got)
	}
}

func TestAReplyThatCannotBeReadIsKeaDown(t *testing.T) {
	// A reply that arrives but cannot be read leaves its command's metrics
	// out, the statistics whole or every HA metric, so the scrape is down
	// and the command is blamed, as when the reply never arrives.
	healthy := collecttest.HealthyKea(t)
	tests := []struct {
		name, command string
		reply         json.RawMessage
	}{
		{"statistics of the wrong type", "statistic-get-all", json.RawMessage(`[1]`)},
		{
			"an HA list of the wrong type", "status-get",
			keatest.DerivedArguments(t, keatest.StatusGet, func(arguments map[string]any) { arguments["high-availability"] = "oops" }),
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := &collecttest.Kea{Replies: maps.Clone(healthy.Replies)}
			kea.Replies[testCase.command] = testCase.reply
			runner := collect.NewRoundRunner(kea, collect.Options{}, logtest.QuietLogger, clocktest.Stopped)

			// Act
			families := gatherRound(t, runner)

			// Assert
			up := promtest.ValuesByLabel(families, "kea_command_up", "command")
			if commandUp, reported := up[testCase.command]; promtest.SumOf(families, "kea_up") != 0 || !reported || commandUp != 0 {
				t.Errorf("kea_up %v, kea_command_up %v; want 0, and %s 0", promtest.SumOf(families, "kea_up"), up, testCase.command)
			}
		})
	}
}

func TestAnUnreachableKeaReportsDownRatherThanFailing(t *testing.T) {
	// A dead control socket must produce kea_up 0, not a panic and not an
	// empty scrape: "down" has to be observable.

	// Arrange
	runner := collect.NewRoundRunner(&collecttest.Kea{}, collect.Options{}, logtest.QuietLogger, clocktest.Stopped)

	// Act
	families := gatherRound(t, runner)

	// Assert
	if got := promtest.SumOf(families, "kea_up"); got != 0 || len(families) == 0 {
		t.Errorf("kea_up = %v over %d families, want 0 when the control socket errors", got, len(families))
	}
}

func TestMetricNamesSatisfyPromlint(t *testing.T) {
	// Catches convention breaches automatically, such as a gauge carrying the
	// _total suffix, which is reserved for counters.

	// Arrange
	runner := collect.NewRoundRunner(collecttest.HealthyKea(t), collect.Options{}, logtest.QuietLogger, clocktest.Stopped)
	round := prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) { return runner.Gather(t.Context()) })

	// Act
	problems, err := testutil.GatherAndLint(round)

	// Assert
	if err != nil {
		t.Fatalf("lint: %v", err)
	}
	for _, problem := range problems {
		t.Errorf("promlint: %s: %s", problem.Metric, problem.Text)
	}
}

func TestAHealthyKeaYieldsAtLeastTodaysMetricCount(t *testing.T) {
	// A round of a healthy Kea yields at least as many metrics as it does
	// today.

	// Arrange
	runner := collect.NewRoundRunner(collecttest.HealthyKea(t), collect.Options{}, logtest.QuietLogger, clocktest.Stopped)
	// A floor, not an equality: adding metrics is expected, losing them is a
	// regression. emittedToday is what the real captures produce today;
	// raise it when metrics are added, since a floor below today's count
	// silently tolerates losing them.
	const emittedToday = 104

	// Act
	families := gatherRound(t, runner)

	// Assert
	count := 0
	for _, family := range families {
		count += len(family.GetMetric())
	}
	if count < emittedToday {
		t.Errorf("a round yielded %d metrics, want at least %d", count, emittedToday)
	}
}

func TestConcurrentScrapesAreRaceFree(t *testing.T) {
	// Overlapping scrapes each run a round, concurrently, so every scraper's
	// state must be safe under that. Statistics the exporter does not know
	// make every scrape note unmapped keys, and a failing status-get
	// makes every scrape count an error, so an unsynchronised write to either
	// is what `go test -race` flags here, and a lost or doubled note shows in
	// the count.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"statistic-get-all": keatest.DriftedStatistics(t)}}
	runner := collect.NewRoundRunner(kea, collect.Options{}, logtest.QuietLogger, clocktest.Stopped)
	const scrapes = 8

	// Act
	var running sync.WaitGroup
	for range scrapes {
		running.Go(func() { _, _ = runner.Gather(t.Context()) })
	}
	running.Wait()

	// Assert
	if got := promtest.SumOf(gatherRound(t, runner), "kea_exporter_unhandled_statistics"); got != float64(len(keatest.FutureStatistics)) {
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
	runner := collect.NewRoundRunner(kea, collect.Options{}, logtest.QuietLogger, clocktest.Stopped)

	// Act
	families := gatherRound(t, runner)

	// Assert
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_addresses_assigned", "subnet"); got["1"] != 23 {
		t.Errorf("kea_dhcp4_addresses_assigned = %v, want subnet 1 at 23 beside the colliding relationships", got)
	}
}
