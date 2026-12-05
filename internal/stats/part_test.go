package stats

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/scrape/scrapetest"
	"github.com/dimidur/kea-prom-exporter/internal/stats/statstest"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

// Tests for part.go: what each statistic in Kea's reply becomes.

// partAnswering is the part on its own, logging to logger, with Kea
// answering statistic-get-all with arguments.
func partAnswering(arguments json.RawMessage, logger *slog.Logger) *scrapetest.PartCollector {
	return scrapetest.Answering(NewPart(logger), arguments)
}

// leaseCounters are the lease lifecycle counters with the help text each is
// exported with. The per-subnet ones carry subnet="1", the only subnet in the
// captures.
var leaseCounters = []struct {
	name      string
	help      string
	perSubnet bool
}{
	{"kea_dhcp4_assignments_total", "Addresses assigned to clients since Kea started or the statistic was reset, server-wide: new leases and expired leases taken up again, not renewals. Kept across a configuration change.", false},
	{"kea_dhcp4_assignments_by_subnet_total", "The same assignments, by subnet: never add them to kea_dhcp4_assignments_total. Kea resets these to 0 on every configuration change.", true},
	{"kea_dhcp4_leases_reclaimed_total", "Expired leases Kea has reclaimed since it started or the statistic was reset, server-wide. Kept across a configuration change.", false},
	{"kea_dhcp4_leases_reclaimed_by_subnet_total", "The same reclaimed leases, by subnet: never add them to kea_dhcp4_leases_reclaimed_total. Kea resets these to 0 on every configuration change.", true},
	{"kea_dhcp4_declined_reclaimed_total", "Declined addresses Kea has returned to the pool after their probation since it started or the statistic was reset, server-wide. Each is also counted in kea_dhcp4_leases_reclaimed_total, so never add the two. Kept across a configuration change.", false},
	{"kea_dhcp4_declined_reclaimed_by_subnet_total", "The same returned addresses, by subnet: never add them to kea_dhcp4_declined_reclaimed_total. Kea resets these to 0 on every configuration change.", true},
	{"kea_dhcp4_lease_reuses_total", "Requests and offers Kea answered from the client's existing lease without writing it to the lease database (lease caching), by subnet.", true},
	{"kea_dhcp4_reservation_conflicts_total", "Times a client's reserved address was held by another client's lease, by the subnet of that lease.", true},
}

// leaseCounterNames are the families leaseCounters describes.
func leaseCounterNames() []string {
	names := make([]string, 0, len(leaseCounters))
	for _, counter := range leaseCounters {
		names = append(names, counter.name)
	}
	return names
}

// leaseCounterExposition is the text exposition of every lease counter with
// the value `values` holds for it, for testutil.CollectAndCompare. Each counter
// needs a value, so a family left out of a test is a failure, not a 0.
func leaseCounterExposition(t *testing.T, values map[string]float64) string {
	t.Helper()
	var text strings.Builder
	for _, counter := range leaseCounters {
		value, ok := values[counter.name]
		if !ok {
			t.Fatalf("no expected value for %s", counter.name)
		}
		labels := ""
		if counter.perSubnet {
			labels = `{subnet="1"}`
		}
		fmt.Fprintf(&text, "# HELP %s %s\n# TYPE %s counter\n%s%s %v\n",
			counter.name, counter.help, counter.name, counter.name, labels, value)
	}
	return text.String()
}

func TestTheHealthyCaptureYieldsItsSubnetsAndLeaseCounters(t *testing.T) {
	// The values the part derives from a real Kea capture. Exact values, not
	// "the family is non-empty": a presence check passes for a mislabelled
	// aggregate, such as pkt4-sent emitted as type="sent" beside the real
	// types, which doubles any sum().

	// Arrange
	collector := partAnswering(keatest.Arguments(t, keatest.StatisticGetAll), scrapetest.QuietLogger)
	subnetExpected := `
# HELP kea_dhcp4_addresses_assigned Currently assigned IPv4 addresses in the subnet, for configured subnets only. Includes declined addresses: Kea keeps them assigned so pool-utilisation stays meaningful, so do not add kea_dhcp4_addresses_declined to this.
# TYPE kea_dhcp4_addresses_assigned gauge
kea_dhcp4_addresses_assigned{subnet="1"} 23
# HELP kea_dhcp4_addresses_capacity Pool size: total IPv4 addresses in the subnet's pools.
# TYPE kea_dhcp4_addresses_capacity gauge
kea_dhcp4_addresses_capacity{subnet="1"} 121
`
	// The server-wide counters run ahead of the per-subnet ones because the
	// primary reloaded its configuration after it started
	// (docs/explanation/metrics.md, "Counters Kea resets on reconfiguration").
	leaseCountersExpected := leaseCounterExposition(t, map[string]float64{
		"kea_dhcp4_assignments_total":                  47,
		"kea_dhcp4_assignments_by_subnet_total":        25,
		"kea_dhcp4_leases_reclaimed_total":             47,
		"kea_dhcp4_leases_reclaimed_by_subnet_total":   25,
		"kea_dhcp4_declined_reclaimed_total":           0,
		"kea_dhcp4_declined_reclaimed_by_subnet_total": 0,
		"kea_dhcp4_lease_reuses_total":                 83712,
		"kea_dhcp4_reservation_conflicts_total":        0,
	})

	// Act + Assert
	if err := testutil.CollectAndCompare(collector, strings.NewReader(subnetExpected),
		"kea_dhcp4_addresses_assigned", "kea_dhcp4_addresses_capacity"); err != nil {
		t.Errorf("subnet metrics: %v", err)
	}
	if err := testutil.CollectAndCompare(collector, strings.NewReader(leaseCountersExpected), leaseCounterNames()...); err != nil {
		t.Errorf("lease counters: %v", err)
	}
	if collector.Err != nil {
		t.Errorf("scraping the healthy capture failed: %v", collector.Err)
	}
}

func TestPacketTypesDoNotIncludeTheAggregate(t *testing.T) {
	// pkt4-sent is the total of the per-type series
	// (docs/explanation/metrics.md, "Totals of other series are not exported"),
	// so emitting it as type="sent" would double sum(). This capture sent only
	// offers and ACKs, so there the per-type series sum to exactly the total.

	// Arrange
	aggregate, kind := newestSample(keatest.Statistics[json.RawMessage](t, keatest.StatisticGetAll)["pkt4-sent"])
	if kind != sampleNumber {
		t.Fatal("capture has no pkt4-sent aggregate to guard against")
	}
	collector := partAnswering(keatest.Arguments(t, keatest.StatisticGetAll), scrapetest.QuietLogger)

	// Act
	families := scrapetest.Gather(t, collector)

	// Assert
	var sum float64
	for metric := range scrapetest.FamilyMetrics(families, "kea_dhcp4_packets_sent_total") {
		for _, label := range metric.GetLabel() {
			if label.GetName() == "type" && (label.GetValue() == "sent" || label.GetValue() == "received") {
				t.Errorf("aggregate exported as a packet type: type=%q", label.GetValue())
			}
		}
		sum += scrapetest.SampleValue(metric)
	}
	if sum != aggregate {
		t.Errorf("per-type packets sum to %v, Kea's aggregate is %v; on this capture they agree", sum, aggregate)
	}
}

func TestUndecodableStatisticsFailTheScrape(t *testing.T) {
	// statistic-get-all arguments that do not decode are a broken scrape, not
	// an empty statistic set: kea_up 1 with no lease metrics would hide it,
	// and the error must say whose reply was unusable.

	// Arrange
	collector := partAnswering(json.RawMessage(`["not-an-object"]`), scrapetest.QuietLogger)

	// Act
	scrapetest.CollectAll(collector)

	// Assert
	if collector.Err == nil || !strings.Contains(collector.Err.Error(), "decode statistic-get-all arguments") {
		t.Errorf("Scrape error = %v, want the decode failure attributed to statistic-get-all", collector.Err)
	}
}

func TestPerPoolStatisticsAreNotDoubleCounted(t *testing.T) {
	// The per-pool keys must be skipped (docs/explanation/metrics.md, "Totals
	// of other series are not exported").

	// Arrange
	statistics := keatest.Statistics[json.RawMessage](t, keatest.StatisticGetAll)
	var perPool int
	for key := range statistics {
		if strings.Contains(key, ".pool[") {
			perPool++
		}
	}
	if perPool == 0 {
		t.Fatal("capture lost its per-pool statistics; this guard is now vacuous")
	}
	// One assigned-addresses series per configured subnet, never per pool.
	subnets := map[string]struct{}{}
	for key := range statistics {
		if strings.HasPrefix(key, "subnet[") && strings.HasSuffix(key, "].assigned-addresses") {
			subnets[key[:strings.Index(key, "]")]] = struct{}{}
		}
	}
	wantSeries := len(subnets)
	collector := partAnswering(keatest.Arguments(t, keatest.StatisticGetAll), scrapetest.QuietLogger)

	// Act
	families := scrapetest.Gather(t, collector)

	// Assert
	series := -1
	for _, family := range families {
		if family.GetName() == "kea_dhcp4_addresses_assigned" {
			series = len(family.GetMetric())
		}
	}
	if series != wantSeries {
		t.Errorf("kea_dhcp4_addresses_assigned has %d series (-1: absent), want %d, one per subnet with per-pool keys excluded",
			series, wantSeries)
	}
}

func TestAMappedStatisticWithNoValueIsLeftOutNotUnhandled(t *testing.T) {
	// A mapped statistic with no value to report (docs/explanation/metrics.md,
	// "Statistics the exporter cannot export") is left out: exporting it anyway
	// would publish a confident 0. Its readable sibling still is exported. Its
	// mapping is complete, so counting it as unhandled would send the reader
	// looking for a gap that does not exist.
	tests := []struct {
		name, samples string
	}{
		{"empty sample list", `[]`},
		{"null value", `[[null,"2026-08-02 20:04:57"]]`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			arguments := json.RawMessage(`{
			  "subnet[1].assigned-addresses":` + testCase.samples + `,
			  "subnet[1].total-addresses":[[256,"2026-08-02 20:04:57"]]}`)
			logger, logs := scrapetest.CapturingLogger(slog.LevelDebug)
			collector := partAnswering(arguments, logger)
			wantSeries := map[string]int{"kea_dhcp4_addresses_assigned": 0, "kea_dhcp4_addresses_capacity": 1}

			// Act
			families := scrapetest.Gather(t, collector)

			// Assert
			series := map[string]int{}
			for _, family := range families {
				series[family.GetName()] = len(family.GetMetric())
			}
			for name, want := range wantSeries {
				if series[name] != want {
					t.Errorf("%s has %d series, want %d", name, series[name], want)
				}
			}
			if got := scrapetest.SumOf(families, "kea_exporter_unhandled_statistics"); got != 0 {
				t.Errorf("kea_exporter_unhandled_statistics = %v, want 0 for a mapped statistic with no value", got)
			}
			if !strings.Contains(logs.String(), `msg="statistic has no value; not exported this scrape" statistic=subnet[1].assigned-addresses`) {
				t.Errorf("log = %q, want the missing value named at debug", logs.String())
			}
		})
	}
}

func TestRemovedSubnetsLeaveOutTheirAssignedGauge(t *testing.T) {
	// A subnet without a capacity has its assigned-addresses gauge left out
	// and everything else exported (docs/explanation/metrics.md, "A removed
	// subnet's assigned gauge is left out"). The left-out gauge is not read
	// either: its unreadable value would otherwise count as unhandled.

	// Arrange: subnet 1 configured, subnet 2 removed with leases remaining.
	arguments := json.RawMessage(`{
	  "subnet[1].total-addresses":[[121,"2026-08-02 20:04:57"]],
	  "subnet[1].assigned-addresses":[[23,"2026-08-02 20:04:57"]],
	  "subnet[1].declined-addresses":[[1,"2026-08-02 20:04:57"]],
	  "subnet[2].assigned-addresses":[["text","2026-08-02 20:04:57"]],
	  "subnet[2].declined-addresses":[[3,"2026-08-02 20:04:57"]],
	  "subnet[2].reclaimed-leases":[[4,"2026-08-02 20:04:57"]],
	  "subnet[2].v4-lease-reuses":[[7,"2026-08-02 20:04:57"]]}`)
	collector := partAnswering(arguments, scrapetest.QuietLogger)

	// Act
	families := scrapetest.Gather(t, collector)

	// Assert
	want := map[string]map[string]float64{
		"kea_dhcp4_addresses_assigned":               {"1": 23},
		"kea_dhcp4_addresses_declined":               {"1": 1, "2": 3},
		"kea_dhcp4_addresses_capacity":               {"1": 121},
		"kea_dhcp4_leases_reclaimed_by_subnet_total": {"2": 4},
		"kea_dhcp4_lease_reuses_total":               {"2": 7},
	}
	for name, wantValues := range want {
		if got := scrapetest.ValuesByLabel(families, name, "subnet"); !maps.Equal(got, wantValues) {
			t.Errorf("%s = %v, want %v", name, got, wantValues)
		}
	}
	if got := scrapetest.SumOf(families, "kea_exporter_unhandled_statistics"); got != 0 {
		t.Errorf("kea_exporter_unhandled_statistics = %v, want 0: a left-out gauge is neither read nor drift", got)
	}
}

func TestNoConfiguredSubnetLeavesOutEveryAssignedGauge(t *testing.T) {
	// With no subnet configured, Kea reports no total-addresses at all, so
	// every assigned-addresses gauge belongs to a removed subnet; the declined
	// gauge stays, and the scrape itself is healthy.

	// Arrange
	arguments := json.RawMessage(`{
	  "subnet[3].assigned-addresses":[[5,"2026-08-02 20:04:57"]],
	  "subnet[3].declined-addresses":[[2,"2026-08-02 20:04:57"]],
	  "pkt4-received":[[10,"2026-08-02 20:04:57"]]}`)
	collector := partAnswering(arguments, scrapetest.QuietLogger)

	// Act
	families := scrapetest.Gather(t, collector)

	// Assert
	if got := scrapetest.ValuesByLabel(families, "kea_dhcp4_addresses_assigned", "subnet"); len(got) != 0 {
		t.Errorf("kea_dhcp4_addresses_assigned = %v, want no series", got)
	}
	if got := scrapetest.ValuesByLabel(families, "kea_dhcp4_addresses_declined", "subnet"); !maps.Equal(got, map[string]float64{"3": 2}) {
		t.Errorf("kea_dhcp4_addresses_declined = %v, want map[3:2]", got)
	}
	if collector.Err != nil {
		t.Errorf("Scrape error = %v, want none", collector.Err)
	}
}

func TestOnlyAMappedStatisticHasItsValueRead(t *testing.T) {
	// A mapped statistic Kea now reports as something other than a number is
	// drift worth counting. An ignored statistic is not exported whatever it
	// holds, so its value type is no reason to report it.

	// Arrange
	arguments := json.RawMessage(`{
	  "subnet[1].total-addresses":[[121,"2026-08-02 20:04:57"]],
	  "subnet[1].assigned-addresses":[["text","2026-08-02 20:04:57"]],
	  "pkt4-received":[["text","2026-08-02 20:04:57"]]}`)
	logger, logs := scrapetest.CapturingLogger(slog.LevelDebug)
	collector := partAnswering(arguments, logger)
	wantUnhandled := []string{"subnet[1].assigned-addresses"}

	// Act
	unhandled := scrapetest.SumFamily(t, collector, "kea_exporter_unhandled_statistics")

	// Assert
	if unhandled != float64(len(wantUnhandled)) {
		t.Errorf("kea_exporter_unhandled_statistics = %v, want %d", unhandled, len(wantUnhandled))
	}
	if logged := statstest.LoggedUnhandled(logs.String()); !slices.Equal(logged, wantUnhandled) {
		t.Errorf("logged unhandled statistics %v, want %v", logged, wantUnhandled)
	}
}

func TestAMalformedSubnetKeyDoesNotFailTheScrape(t *testing.T) {
	// A key that only resembles subnet[N].<name> is unhandled, not read as
	// one, which would duplicate the real key's series and fail the scrape
	// (docs/explanation/metrics.md, "Defensive choices").

	// Arrange
	arguments := json.RawMessage(`{
	  "subnet[1].total-addresses":[[121,"2026-08-02 20:04:57"]],
	  "subnet[1].assigned-addresses":[[23,"2026-08-02 20:04:57"]],
	  "subnet[1]_assigned-addresses":[[23,"2026-08-02 20:04:57"]]}`)
	collector := partAnswering(arguments, scrapetest.QuietLogger)

	// Act
	unhandled := scrapetest.SumFamily(t, collector, "kea_exporter_unhandled_statistics")

	// Assert
	if unhandled != 1 {
		t.Errorf("kea_exporter_unhandled_statistics = %v, want 1 for the malformed key", unhandled)
	}
}

func TestUnhandledStatisticsAreCountedAndLoggedOnce(t *testing.T) {
	// Statistics a later Kea adds reach kea_exporter_unhandled_statistics
	// one per key, and the debug log once per key over repeated scrapes; the
	// gauge agreeing with the log shows neither missed one.

	// Arrange: the supported Kea reports nothing unmapped, so the drift is the
	// statistics a later release might add.
	logger, logs := scrapetest.CapturingLogger(slog.LevelDebug)
	collector := partAnswering(keatest.DriftedStatistics(t), logger)
	const scrapes = 3

	// Act
	for range scrapes - 1 {
		scrapetest.CollectAll(collector)
	}
	families := scrapetest.Gather(t, collector)

	// Assert
	counted := scrapetest.SumOf(families, "kea_exporter_unhandled_statistics")
	if counted != float64(len(keatest.FutureStatistics)) {
		t.Errorf("kea_exporter_unhandled_statistics = %v, want %d, one per unknown key", counted, len(keatest.FutureStatistics))
	}
	logged := slices.Sorted(slices.Values(statstest.LoggedUnhandled(logs.String())))
	if want := slices.Sorted(slices.Values(keatest.FutureStatistics)); !slices.Equal(logged, want) {
		t.Errorf("logged unhandled statistics %v over %d scrapes, want each of %v once", logged, scrapes, want)
	}
}

func TestTheUnhandledCountOutlivesAFailedStatisticGetAll(t *testing.T) {
	// The count is of keys seen since start, not in this reply. A scrape whose
	// statistic-get-all failed still knows them, and dropping the series
	// would read as the drift having gone away.

	// Arrange: one scrape that sees the drift, then Kea stops answering.
	collector := partAnswering(keatest.DriftedStatistics(t), scrapetest.QuietLogger)
	scrapetest.CollectAll(collector)
	collector.Command = scrapetest.AnsweredCommand{Command: cmdStatisticGetAll, Err: errors.New("no reply")}

	// Act
	families := scrapetest.Gather(t, collector)

	// Assert
	counted := scrapetest.SumOf(families, "kea_exporter_unhandled_statistics")
	if counted != float64(len(keatest.FutureStatistics)) {
		t.Errorf("kea_exporter_unhandled_statistics = %v after a failed scrape, want the %d keys seen before", counted, len(keatest.FutureStatistics))
	}
	if collector.Err == nil {
		t.Error("the failed statistic-get-all was not returned")
	}
}

func TestIgnoredStatisticsAreNotReportedAsUnmapped(t *testing.T) {
	// Ignored and unmapped mean different things to a reader: one is a
	// considered omission, the other is drift in Kea. A regression that
	// reclassified the ignored keys would show up here and nowhere else.

	// Arrange
	logger, logs := scrapetest.CapturingLogger(slog.LevelDebug)
	collector := partAnswering(keatest.Arguments(t, keatest.StatisticGetAllWithFailures), logger)
	// The key set rather than the count: a count stays green when one key is
	// reclassified and another appears. The capture has one subnet, so each
	// listed statistic is logged once.
	want := slices.Sorted(slices.Values(statstest.UnmappedStatistics))

	// Act
	unhandled := scrapetest.SumFamily(t, collector, "kea_exporter_unhandled_statistics")

	// Assert
	var got []string
	for _, key := range statstest.LoggedUnhandled(logs.String()) {
		got = append(got, statstest.UnmappedForm(key))
	}
	slices.Sort(got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("unmapped set is\n  %v\nwant\n  %v", got, want)
	}
	if unhandled != float64(len(want)) {
		t.Errorf("kea_exporter_unhandled_statistics = %v but %d keys are tracked", unhandled, len(want))
	}
}

func TestAllocationFailureMetricsAgainstAFailingServer(t *testing.T) {
	// The captured healthy server cannot cover this: it has no allocation
	// failures to report (docs/explanation/metrics.md, "Allocation failures
	// are two metrics"). This capture is derived from the real one and
	// constructed so both partitions sum to the same real total (10), which
	// is the property the two-metric split exists to preserve.

	// Arrange: the part and the expected exposition. The Act is the Gather
	// inside CollectAndCompare below, which is where an arity mismatch would
	// surface the way it does in production: a panic that Gather recovers
	// and returns as an error.
	collector := partAnswering(keatest.Arguments(t, keatest.StatisticGetAllWithFailures), scrapetest.QuietLogger)
	expected := `
# HELP kea_dhcp4_allocation_failures_by_cause_total Server-wide address allocation failures by cause. A second true partition of the SAME failures: no-pools and attempts-exhausted also sum to the total, so do not add this to kea_dhcp4_allocation_failures_by_scope_total.
# TYPE kea_dhcp4_allocation_failures_by_cause_total counter
kea_dhcp4_allocation_failures_by_cause_total{cause="attempts-exhausted"} 7
kea_dhcp4_allocation_failures_by_cause_total{cause="no-pools"} 3
# HELP kea_dhcp4_allocation_failures_by_scope_total Server-wide address allocation failures by where the client was looked up. A true partition: shared-network and subnet sum to the total.
# TYPE kea_dhcp4_allocation_failures_by_scope_total counter
kea_dhcp4_allocation_failures_by_scope_total{scope="shared-network"} 4
kea_dhcp4_allocation_failures_by_scope_total{scope="subnet"} 6
`
	// The golden fixes every value, so the two partitions summing equal
	// (4+6 == 3+7) is pinned by it. Declined addresses are non-zero here, so
	// their golden pins the value and not merely the presence of the family.
	declined := `
# HELP kea_dhcp4_addresses_declined Addresses currently declined, and so withdrawn from use.
# TYPE kea_dhcp4_addresses_declined gauge
kea_dhcp4_addresses_declined{subnet="1"} 2
`

	// Act + Assert
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected),
		"kea_dhcp4_allocation_failures_by_scope_total",
		"kea_dhcp4_allocation_failures_by_cause_total"); err != nil {
		t.Errorf("allocation failure metrics: %v", err)
	}
	if err := testutil.CollectAndCompare(collector, strings.NewReader(declined), "kea_dhcp4_addresses_declined"); err != nil {
		t.Errorf("declined addresses: %v", err)
	}
}

func TestAllocationFailureSeriesExistOnAHealthyServer(t *testing.T) {
	// A healthy server must still export the allocation-failure series, or an
	// alert cannot tell "no failures" from "exporter broken"
	// (docs/explanation/metrics.md, "Allocation failures are two metrics").
	//
	// The real capture is a healthy server, so it is the right evidence.

	// Arrange
	collector := partAnswering(keatest.Arguments(t, keatest.StatisticGetAll), scrapetest.QuietLogger)
	expected := `
# HELP kea_dhcp4_allocation_failures_by_cause_total Server-wide address allocation failures by cause. A second true partition of the SAME failures: no-pools and attempts-exhausted also sum to the total, so do not add this to kea_dhcp4_allocation_failures_by_scope_total.
# TYPE kea_dhcp4_allocation_failures_by_cause_total counter
kea_dhcp4_allocation_failures_by_cause_total{cause="attempts-exhausted"} 0
kea_dhcp4_allocation_failures_by_cause_total{cause="no-pools"} 0
# HELP kea_dhcp4_allocation_failures_by_scope_total Server-wide address allocation failures by where the client was looked up. A true partition: shared-network and subnet sum to the total.
# TYPE kea_dhcp4_allocation_failures_by_scope_total counter
kea_dhcp4_allocation_failures_by_scope_total{scope="shared-network"} 0
kea_dhcp4_allocation_failures_by_scope_total{scope="subnet"} 0
`

	// Act + Assert: present and zero, not absent.
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected),
		"kea_dhcp4_allocation_failures_by_scope_total",
		"kea_dhcp4_allocation_failures_by_cause_total"); err != nil {
		t.Errorf("allocation failures on a healthy server: %v", err)
	}
}

func TestDropReasonsSumToTheDropTotal(t *testing.T) {
	// The drop reasons sum to the drop total (docs/explanation/metrics.md,
	// "Drop reasons and the drop total"), so the two must agree. If they
	// diverge, either Kea changed or a reason is mapped onto the wrong metric.
	//
	// The real capture is the evidence about Kea, and the derived one
	// exercises reasons the capture leaves at zero.
	for _, name := range []string{keatest.StatisticGetAll, keatest.StatisticGetAllWithFailures} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			collector := partAnswering(keatest.Arguments(t, name), scrapetest.QuietLogger)

			// Act: one scrape, since the invariant holds within a scrape.
			families := scrapetest.Gather(t, collector)
			total := scrapetest.SumOf(families, "kea_dhcp4_packets_dropped_total")
			reasons := scrapetest.SumOf(families, "kea_dhcp4_packets_dropped_by_reason_total")

			// Assert
			if total == 0 {
				t.Fatal("capture reports no drops; this guard would be vacuous")
			}
			if reasons != total {
				t.Errorf("drop reasons sum to %v but the total is %v; they must agree", reasons, total)
			}
		})
	}
}

func TestDropMetricsAgainstRealKeaOutput(t *testing.T) {
	// The evidence about Kea has to come from Kea. The real capture carries a
	// live instance of the invariant (pkt4-service-disabled 4 alongside
	// pkt4-receive-drop 4) and every drop reason: Kea reports each from
	// startup, at 0, so any capture has them all. Pinning the whole family
	// here is what catches a reason mapped to the wrong metric or spelled
	// wrong, which a capture built to satisfy a sum cannot.

	// Arrange
	collector := partAnswering(keatest.Arguments(t, keatest.StatisticGetAll), scrapetest.QuietLogger)
	expected := `
# HELP kea_dhcp4_packets_dropped_by_reason_total Inbound DHCPv4 packets dropped, by reason. These sum to kea_dhcp4_packets_dropped_total, so use one or the other; adding them together double-counts.
# TYPE kea_dhcp4_packets_dropped_by_reason_total counter
kea_dhcp4_packets_dropped_by_reason_total{reason="admin-filtered"} 0
kea_dhcp4_packets_dropped_by_reason_total{reason="duplicate"} 0
kea_dhcp4_packets_dropped_by_reason_total{reason="limit-exceeded"} 0
kea_dhcp4_packets_dropped_by_reason_total{reason="not-for-us"} 0
kea_dhcp4_packets_dropped_by_reason_total{reason="parse-failed"} 0
kea_dhcp4_packets_dropped_by_reason_total{reason="processing-failed"} 0
kea_dhcp4_packets_dropped_by_reason_total{reason="queue-full"} 0
kea_dhcp4_packets_dropped_by_reason_total{reason="rfc-violation"} 0
kea_dhcp4_packets_dropped_by_reason_total{reason="service-disabled"} 4
# HELP kea_dhcp4_packets_dropped_total Total inbound DHCPv4 packets dropped. Equal to the sum of kea_dhcp4_packets_dropped_by_reason_total, and stays correct when a Kea release adds a reason this exporter does not know.
# TYPE kea_dhcp4_packets_dropped_total counter
kea_dhcp4_packets_dropped_total 4
`

	// Act + Assert
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected),
		"kea_dhcp4_packets_dropped_by_reason_total", "kea_dhcp4_packets_dropped_total"); err != nil {
		t.Errorf("drop metrics: %v", err)
	}
}

func TestAStandbyDroppingEveryPacketIsAHealthyScrape(t *testing.T) {
	// Captured from the standby of a live hot-standby pair. Every packet it
	// receives is dropped by the HA hook as not-for-us, which none of the
	// primary's captures show, and the scrape is healthy: a standby dropping
	// everything is doing its job.

	// Arrange
	collector := partAnswering(keatest.Arguments(t, keatest.StatisticGetAllStandby), scrapetest.QuietLogger)
	drops := `
# HELP kea_dhcp4_packets_dropped_by_reason_total Inbound DHCPv4 packets dropped, by reason. These sum to kea_dhcp4_packets_dropped_total, so use one or the other; adding them together double-counts.
# TYPE kea_dhcp4_packets_dropped_by_reason_total counter
kea_dhcp4_packets_dropped_by_reason_total{reason="admin-filtered"} 0
kea_dhcp4_packets_dropped_by_reason_total{reason="duplicate"} 0
kea_dhcp4_packets_dropped_by_reason_total{reason="limit-exceeded"} 0
kea_dhcp4_packets_dropped_by_reason_total{reason="not-for-us"} 98836
kea_dhcp4_packets_dropped_by_reason_total{reason="parse-failed"} 0
kea_dhcp4_packets_dropped_by_reason_total{reason="processing-failed"} 0
kea_dhcp4_packets_dropped_by_reason_total{reason="queue-full"} 0
kea_dhcp4_packets_dropped_by_reason_total{reason="rfc-violation"} 0
kea_dhcp4_packets_dropped_by_reason_total{reason="service-disabled"} 0
# HELP kea_dhcp4_packets_dropped_total Total inbound DHCPv4 packets dropped. Equal to the sum of kea_dhcp4_packets_dropped_by_reason_total, and stays correct when a Kea release adds a reason this exporter does not know.
# TYPE kea_dhcp4_packets_dropped_total counter
kea_dhcp4_packets_dropped_total 98836
`

	// Act + Assert
	if err := testutil.CollectAndCompare(collector, strings.NewReader(drops),
		"kea_dhcp4_packets_dropped_by_reason_total", "kea_dhcp4_packets_dropped_total"); err != nil {
		t.Errorf("standby drop metrics: %v", err)
	}
	if collector.Err != nil {
		t.Errorf("scraping a healthy standby failed: %v", collector.Err)
	}
}

func TestStandbyExportsBothLeaseCounterLevelsAsKeaReportsThem(t *testing.T) {
	// The standby reloaded its configuration after it started, so its
	// per-subnet reclaimed leases restarted from 0 while the server-wide count
	// kept going: 56 against 34 (docs/explanation/metrics.md, "Counters Kea
	// resets on reconfiguration"). Both are exported as Kea reports them.

	// Arrange
	collector := partAnswering(keatest.Arguments(t, keatest.StatisticGetAllStandby), scrapetest.QuietLogger)
	expected := leaseCounterExposition(t, map[string]float64{
		"kea_dhcp4_assignments_total":                  0,
		"kea_dhcp4_assignments_by_subnet_total":        0,
		"kea_dhcp4_leases_reclaimed_total":             56,
		"kea_dhcp4_leases_reclaimed_by_subnet_total":   34,
		"kea_dhcp4_declined_reclaimed_total":           0,
		"kea_dhcp4_declined_reclaimed_by_subnet_total": 0,
		"kea_dhcp4_lease_reuses_total":                 0,
		"kea_dhcp4_reservation_conflicts_total":        0,
	})

	// Act + Assert
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected), leaseCounterNames()...); err != nil {
		t.Errorf("standby lease counters: %v", err)
	}
}
