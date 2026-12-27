package collect

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus/testutil"
	dto "github.com/prometheus/client_model/go"
)

// Tests for statistics_scraper.go: what each statistic in Kea's reply
// becomes.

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

func TestSubnetsAndLeaseCountersAreExportedAtTheirExactValues(t *testing.T) {
	// The values the scraper derives from a real Kea capture. Exact values, not
	// "the family is non-empty": a presence check passes for a mislabelled
	// aggregate, such as pkt4-sent emitted as type="sent" beside the real
	// types, which doubles any sum().

	// Arrange
	collector := statisticsCollectorOf(keatest.Arguments(t, keatest.StatisticGetAll))
	subnetExpected := `
# HELP kea_dhcp4_addresses_assigned Currently assigned IPv4 addresses in the subnet, for configured subnets only. Includes declined addresses, which Kea keeps assigned, so do not add kea_dhcp4_addresses_declined to this. Includes leases outside every pool, which kea_dhcp4_addresses_capacity does not count, so this can exceed it.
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
	if outcome := collector.outcome(cmdStatisticGetAll); outcome.kind != succeeded {
		t.Errorf("scraping the healthy capture went %+v, want succeeded", outcome)
	}
}

func TestPacketTypesDoNotIncludeTheAggregate(t *testing.T) {
	// pkt4-sent is the total of the per-type series
	// (docs/explanation/metrics.md, "Totals of other series are not exported"),
	// so emitting it as type="sent" would double sum(). This capture sent only
	// offers and ACKs, so there the per-type series sum to exactly the total.

	// Arrange
	aggregate := keatest.NewestValue(t, keatest.StatisticGetAll, "pkt4-sent")
	collector := statisticsCollectorOf(keatest.Arguments(t, keatest.StatisticGetAll))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	var sum float64
	for metric := range promtest.FamilyMetrics(families, "kea_dhcp4_packets_sent_total") {
		for _, label := range metric.GetLabel() {
			if label.GetName() == "type" && (label.GetValue() == "sent" || label.GetValue() == "received") {
				t.Errorf("aggregate exported as a packet type: type=%q", label.GetValue())
			}
		}
		sum += promtest.SampleValue(metric)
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
	collector := statisticsCollectorOf(json.RawMessage(`["not-an-object"]`))

	// Act
	promtest.CollectAll(collector)

	// Assert
	if outcome := collector.outcome(cmdStatisticGetAll); !isDecodeFailureOf(outcome, cmdStatisticGetAll) {
		t.Errorf("statistic-get-all went %+v, want failed by a decode error that names it", outcome)
	}
}

func TestPerPoolStatisticsAreNotDoubleCounted(t *testing.T) {
	// The per-pool keys never feed kea_dhcp4_addresses_assigned
	// (docs/explanation/metrics.md, "Totals of other series are not
	// exported").

	// Arrange
	newest := keatest.NewestValues(t, keatest.StatisticGetAll)
	if len(keatest.PoolStatistics(newest)) == 0 {
		t.Fatal("capture lost its per-pool statistics; this guard is now vacuous")
	}
	// One assigned-addresses series per configured subnet, never per pool.
	wantSeries := len(keatest.SubnetValues(newest, keatest.AssignedAddresses))
	collector := statisticsCollectorOf(keatest.Arguments(t, keatest.StatisticGetAll))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if series := promtest.FamilySize(families, "kea_dhcp4_addresses_assigned"); series != wantSeries {
		t.Errorf("kea_dhcp4_addresses_assigned has %d series, want %d, one per subnet with per-pool keys excluded",
			series, wantSeries)
	}
}

// reconfiguredPoolSeries are the series of each family of the statistics of
// a subnet's pools that the reconfigured pools capture yields, by family and
// then subnet/pool: Kea's value for each configured pool, and none for
// subnet 2's pool-id 0, which none of its pools has.
var reconfiguredPoolSeries = map[string]map[string]float64{
	"kea_dhcp4_addresses_capacity_by_pool":       {"1/0": 15, "2/7": 5, "2/9": 10, "3/0": 10, "4/0": 10, "6/0": 10},
	"kea_dhcp4_addresses_assigned_by_pool":       {"1/0": 3, "2/7": 1, "2/9": 2, "3/0": 0, "4/0": 0, "6/0": 0},
	"kea_dhcp4_addresses_declined_by_pool":       {"1/0": 0, "2/7": 0, "2/9": 0, "3/0": 0, "4/0": 0, "6/0": 0},
	"kea_dhcp4_assignments_by_pool_total":        {"1/0": 0, "2/7": 0, "2/9": 0, "3/0": 0, "4/0": 0, "6/0": 0},
	"kea_dhcp4_leases_reclaimed_by_pool_total":   {"1/0": 0, "2/7": 0, "2/9": 0, "3/0": 0, "4/0": 0, "6/0": 0},
	"kea_dhcp4_declined_reclaimed_by_pool_total": {"1/0": 0, "2/7": 0, "2/9": 0, "3/0": 0, "4/0": 0, "6/0": 0},
}

// poolSeries returns the value of each series of the family called name in
// families, by its subnet and pool labels, written as subnet/pool.
func poolSeries(families []*dto.MetricFamily, name string) map[string]float64 {
	series := map[string]float64{}
	for metric := range promtest.FamilyMetrics(families, name) {
		labels := promtest.Labels(metric)
		series[labels["subnet"]+"/"+labels["pool"]] = promtest.SampleValue(metric)
	}
	return series
}

func TestPoolStatisticsAreExportedUnderNamesOfTheirOwnWhenAskedFor(t *testing.T) {
	// With the per-pool export on, each statistic of a subnet's pools is a
	// series of its own family, labelled with the subnet and the pool-id, at
	// Kea's value; subnet 2's pool-id 0, which none of its pools has and
	// which Kea counts leases under at every recount, has no assigned
	// series.

	// Arrange
	want := reconfiguredPoolSeries
	collector := statisticsCollectorWith(StatisticsOptions{ExportPools: true}, &collecttest.KeyRecorder{},
		keatest.Arguments(t, keatest.StatisticGetAllPoolsReconfigured321))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	for name, wantSeries := range want {
		if got := poolSeries(families, name); !maps.Equal(got, wantSeries) {
			t.Errorf("%s holds %v by subnet/pool, want %v", name, got, wantSeries)
		}
	}
}

func TestASubnetWhosePoolsKeaCountsAgainLosesItsPoolCapacityAndAssignedGauges(t *testing.T) {
	// Right after a subnet4-add Kea counts subnets 1 and 2's pools twice, so
	// their pools' capacity and assigned gauges are left out, each subnet
	// logged with both capacities; their declined gauges and counters, and
	// the added subnet 3's every gauge, are exported as Kea reports them.

	// Arrange
	want := map[string]map[string]float64{
		"kea_dhcp4_addresses_capacity_by_pool":     {"3/0": 10},
		"kea_dhcp4_addresses_assigned_by_pool":     {"3/0": 0},
		"kea_dhcp4_addresses_declined_by_pool":     {"1/0": 0, "2/7": 0, "2/9": 0, "3/0": 0},
		"kea_dhcp4_assignments_by_pool_total":      {"1/0": 0, "2/7": 0, "2/9": 0, "3/0": 0},
		"kea_dhcp4_leases_reclaimed_by_pool_total": {"1/0": 0, "2/7": 0, "2/9": 0, "3/0": 0},
	}
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	collector := statisticsCollectorWith(StatisticsOptions{ExportPools: true}, &collecttest.KeyRecorder{},
		keatest.Arguments(t, keatest.StatisticGetAllPoolsAfterSubnet4Add321))
	collector.log = logger

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	for name, wantSeries := range want {
		if got := poolSeries(families, name); !maps.Equal(got, wantSeries) {
			t.Errorf("%s holds %v by subnet/pool, want %v", name, got, wantSeries)
		}
	}
	for _, subnet := range []string{"1", "2"} {
		if !records.Has(slog.LevelDebug, unbalancedPoolsMessage, slog.String("subnet", subnet), slog.Bool("capacities_read", true),
			slog.Float64("pools_capacity", 30), slog.Float64("subnet_capacity", 15)) {
			t.Errorf("logged %+v, want subnet %s's pools named at debug with both capacities", records.All(), subnet)
		}
	}
}

// unbalancedPoolsMessage is the message a scrape logs a subnet with,
// whose pools' capacity and assigned gauges it leaves out.
const unbalancedPoolsMessage = "per-pool capacity and assigned gauges left out; the pools' capacities do not add up to the subnet's"

func TestASubnetWhosePoolCapacityCannotBeReadIsLoggedWithoutItsCapacities(t *testing.T) {
	// A capacity Kea reports no number for cannot be logged as one, and a
	// placeholder number would read as a real capacity, so the record says
	// the capacities were not read and carries neither.

	// Arrange
	arguments := keatest.DerivedArguments(t, keatest.StatisticGetAllPoolsReconfigured321, func(stats map[string]any) {
		stats["subnet[2].pool[9].total-addresses"] = keaSamples("text")
	})
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	collector := statisticsCollectorWith(StatisticsOptions{ExportPools: true}, &collecttest.KeyRecorder{}, arguments)
	collector.log = logger

	// Act
	promtest.Gather(t, collector)

	// Assert
	var logged []logtest.Record
	for _, record := range records.All() {
		if record.Message == unbalancedPoolsMessage {
			logged = append(logged, record)
		}
	}
	if len(logged) != 1 || logged[0].Attrs["subnet"].String() != "2" || logged[0].Attrs["capacities_read"].Bool() {
		t.Fatalf("logged %+v, want one record of subnet 2 with capacities_read false", logged)
	}
	for _, attribute := range []string{"pools_capacity", "subnet_capacity"} {
		if value, ok := logged[0].Attrs[attribute]; ok {
			t.Errorf("the record carries %s %v, want no capacity for capacities not read", attribute, value)
		}
	}
}

func TestNoPoolCapacityOrAssignedGaugeIsExportedWhileEverySubnetsPoolsAreCountedAgain(t *testing.T) {
	// The failures capture was taken after a subnet4-add of a subnet without
	// pools, so every subnet with pools is counted twice: none has a pool
	// capacity or assigned gauge, while their declined gauges stay.

	// Arrange
	collector := statisticsCollectorWith(StatisticsOptions{ExportPools: true}, &collecttest.KeyRecorder{},
		keatest.Arguments(t, keatest.StatisticGetAllWithFailures321))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	for _, name := range []string{"kea_dhcp4_addresses_capacity_by_pool", "kea_dhcp4_addresses_assigned_by_pool"} {
		if size := promtest.FamilySize(families, name); size != 0 {
			t.Errorf("%s has %d series, want none", name, size)
		}
	}
	if got := len(poolSeries(families, "kea_dhcp4_addresses_declined_by_pool")); got != 4 {
		t.Errorf("kea_dhcp4_addresses_declined_by_pool has %d series, want one for each of the 4 subnets with pools", got)
	}
}

func TestPoolStatisticsAreNeitherDescribedNorExportedUnlessAskedFor(t *testing.T) {
	// The per-pool export is off by default, so a round exports no family
	// of a subnet's pools and describes none, while the subnet's own
	// families are exported from the same reply.

	// Arrange
	collector := statisticsCollectorOf(keatest.Arguments(t, keatest.StatisticGetAllPoolsReconfigured321))

	// Act
	described := promtest.DescribedNames(t, collector)
	families := promtest.Gather(t, collector)

	// Assert
	for name := range reconfiguredPoolSeries {
		if size := promtest.FamilySize(families, name); size != 0 || slices.Contains(described, name) {
			t.Errorf("%s is exported with %d series (described %v), want neither", name, size, slices.Contains(described, name))
		}
	}
	if size := promtest.FamilySize(families, "kea_dhcp4_addresses_capacity"); size == 0 {
		t.Error("kea_dhcp4_addresses_capacity is not exported either, so the reply was not read")
	}
}

func TestTheSubnetsOwnStatisticsAreTheSameWithOrWithoutThePools(t *testing.T) {
	// The per-pool export adds families of its own and changes no other: a
	// subnet's series, and every server-wide one, are the same with it on
	// as off.

	// Arrange
	arguments := keatest.Arguments(t, keatest.StatisticGetAllPoolsReconfigured321)

	// Act
	without := promtest.Gather(t, statisticsCollectorOf(arguments))
	with := promtest.Gather(t, statisticsCollectorWith(StatisticsOptions{ExportPools: true}, &collecttest.KeyRecorder{}, arguments))

	// Assert
	var names []string
	for _, family := range without {
		names = append(names, family.GetName())
	}
	if got, want := promtest.Series(t, with, names...), promtest.Series(t, without, names...); got != want {
		t.Errorf("with the per-pool export the other families are\n%s\nwant as without it\n%s", got, want)
	}
}

func TestAMappedStatisticWithNoValueIsLeftOutNotUnhandled(t *testing.T) {
	// A mapped statistic with no value to report (docs/explanation/metrics.md,
	// "Statistics the exporter cannot export") is left out: exporting it anyway
	// would publish a confident 0. Its readable sibling still is exported. Its
	// mapping is complete, so counting it as unhandled would send the reader
	// looking for a gap that does not exist.
	tests := []struct {
		name    string
		samples []any
	}{
		{"empty sample list", []any{}},
		{"null value", keaSamples(nil)},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange: the real capture, subnet 1's assigned gauge with no
			// value beside its capacity.
			arguments := derivedStatistics(t, func(stats map[string]any) {
				stats["subnet[1].assigned-addresses"] = testCase.samples
			})
			logger, records := logtest.CapturingLogger(slog.LevelDebug)
			unhandled := &collecttest.KeyRecorder{}
			collector := statisticsCollectorCountingIn(unhandled, arguments)
			collector.log = logger
			wantSeries := map[string]int{"kea_dhcp4_addresses_assigned": 0, "kea_dhcp4_addresses_capacity": 1}

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			for name, want := range wantSeries {
				if got := promtest.FamilySize(families, name); got != want {
					t.Errorf("%s has %d series, want %d", name, got, want)
				}
			}
			if len(unhandled.Keys) != 0 {
				t.Errorf("noted %q as unhandled, want nothing for a mapped statistic with no value", unhandled.Keys)
			}
			if !records.Has(slog.LevelDebug, "statistic has no value; not exported this scrape",
				slog.String("statistic", "subnet[1].assigned-addresses")) {
				t.Errorf("logged %+v, want the missing value named at debug", records.All())
			}
		})
	}
}

func TestRemovedSubnetsLeaveOutTheirAssignedGauge(t *testing.T) {
	// A subnet without a capacity has its assigned-addresses gauge left out
	// and everything else exported (docs/explanation/metrics.md, "A removed
	// subnet's assigned gauge is left out"). The left-out gauge is not read
	// either: its unreadable value would otherwise count as unhandled.

	// Arrange: the real capture, its subnet 1 configured, with subnet 2
	// removed and leases of it remaining, its assigned gauge unreadable.
	arguments := derivedStatistics(t, func(stats map[string]any) {
		stats["subnet[2].assigned-addresses"] = keaSamples("text")
		stats["subnet[2].declined-addresses"] = keaSamples(3)
		stats["subnet[2].reclaimed-leases"] = keaSamples(4)
		stats["subnet[2].v4-lease-reuses"] = keaSamples(7)
	})
	unhandled := &collecttest.KeyRecorder{}
	collector := statisticsCollectorCountingIn(unhandled, arguments)

	// Act
	families := promtest.Gather(t, collector)

	// Assert: subnet 1's values are the capture's.
	want := map[string]map[string]float64{
		"kea_dhcp4_addresses_assigned":               {"1": 23},
		"kea_dhcp4_addresses_declined":               {"1": 0, "2": 3},
		"kea_dhcp4_addresses_capacity":               {"1": 121},
		"kea_dhcp4_leases_reclaimed_by_subnet_total": {"1": 25, "2": 4},
		"kea_dhcp4_lease_reuses_total":               {"1": 83712, "2": 7},
	}
	for name, wantValues := range want {
		if got := promtest.ValuesByLabel(families, name, "subnet"); !maps.Equal(got, wantValues) {
			t.Errorf("%s = %v, want %v", name, got, wantValues)
		}
	}
	if len(unhandled.Keys) != 0 {
		t.Errorf("noted %q as unhandled, want nothing: a left-out gauge is neither read nor drift", unhandled.Keys)
	}
}

func TestNoConfiguredSubnetLeavesOutEveryAssignedGauge(t *testing.T) {
	// With no subnet configured, Kea reports no total-addresses at all, so
	// every assigned-addresses gauge belongs to a removed subnet; the declined
	// gauge stays, and the scrape itself is healthy.

	// Arrange: the real capture without subnet 1's capacity, and a subnet 3
	// with leases remaining.
	arguments := derivedStatistics(t, func(stats map[string]any) {
		delete(stats, "subnet[1].total-addresses")
		stats["subnet[3].assigned-addresses"] = keaSamples(5)
		stats["subnet[3].declined-addresses"] = keaSamples(2)
	})
	collector := statisticsCollectorOf(arguments)

	// Act
	families := promtest.Gather(t, collector)

	// Assert: subnet 1's declined value is the capture's.
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_addresses_assigned", "subnet"); len(got) != 0 {
		t.Errorf("kea_dhcp4_addresses_assigned = %v, want no series", got)
	}
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_addresses_declined", "subnet"); !maps.Equal(got, map[string]float64{"1": 0, "3": 2}) {
		t.Errorf("kea_dhcp4_addresses_declined = %v, want map[1:0 3:2]", got)
	}
	if outcome := collector.outcome(cmdStatisticGetAll); outcome.kind != succeeded {
		t.Errorf("statistic-get-all went %+v, want succeeded", outcome)
	}
}

func TestOnlyAMappedStatisticHasItsValueRead(t *testing.T) {
	// A mapped statistic Kea now reports as something other than a number is
	// drift worth counting. A statistic deliberately not exported is left
	// out whatever it holds, so its value type is no reason to report it.

	// Arrange: the real capture, a mapped statistic and one not exported
	// reported as text.
	arguments := derivedStatistics(t, func(stats map[string]any) {
		stats["subnet[1].assigned-addresses"] = keaSamples("text")
		stats["pkt4-received"] = keaSamples("text")
	})
	unhandled := &collecttest.KeyRecorder{}
	collector := statisticsCollectorCountingIn(unhandled, arguments)

	// Act
	promtest.CollectAll(collector)

	// Assert
	if want := []string{"subnet[1].assigned-addresses"}; !slices.Equal(unhandled.Keys, want) {
		t.Errorf("noted %q as unhandled, want %q", unhandled.Keys, want)
	}
}

func TestAMalformedSubnetKeyDoesNotFailTheScrape(t *testing.T) {
	// A key that only resembles subnet[N].<name> is unhandled, not read as
	// one, which would duplicate the real key's series and fail the scrape
	// (docs/explanation/metrics.md, "Defensive choices").

	// Arrange: the real capture, with a key that resembles one of its own.
	arguments := derivedStatistics(t, func(stats map[string]any) {
		stats["subnet[1]_assigned-addresses"] = keaSamples(23)
	})
	unhandled := &collecttest.KeyRecorder{}
	collector := statisticsCollectorCountingIn(unhandled, arguments)

	// Act
	promtest.Gather(t, collector)

	// Assert
	if want := []string{"subnet[1]_assigned-addresses"}; !slices.Equal(unhandled.Keys, want) {
		t.Errorf("noted %q as unhandled, want %q", unhandled.Keys, want)
	}
}

func TestStatisticsALaterKeaAddsAreNotedAsUnhandled(t *testing.T) {
	// A statistic the mapping does not know is drift to surface, not a
	// failure: each is noted, and the scrape still succeeds.

	// Arrange: the supported Kea reports nothing unmapped, so the drift is the
	// statistics a later release might add.
	unhandled := &collecttest.KeyRecorder{}
	collector := statisticsCollectorCountingIn(unhandled, keatest.DriftedStatistics(t))

	// Act
	promtest.CollectAll(collector)

	// Assert
	noted := slices.Sorted(slices.Values(unhandled.Keys))
	if want := slices.Sorted(slices.Values(keatest.FutureStatistics)); !slices.Equal(noted, want) {
		t.Errorf("noted %q as unhandled, want each of %q", noted, want)
	}
	if outcome := collector.outcome(cmdStatisticGetAll); outcome.kind != succeeded {
		t.Errorf("statistic-get-all went %+v, want succeeded", outcome)
	}
}

func TestTheUnhandledCountIsSentWhenStatisticGetAllFails(t *testing.T) {
	// The count is of keys seen since start, not in this reply. A scrape whose
	// statistic-get-all failed still sends it, and dropping the series would
	// read as the drift having gone away.

	// Arrange: a Kea with no reply to statistic-get-all.
	unhandled := &collecttest.KeyRecorder{}
	collector := statisticsCollectorCountingIn(unhandled, nil)

	// Act
	promtest.CollectAll(collector)

	// Assert
	if unhandled.Emits != 1 {
		t.Errorf("the unhandled count was sent %d times by a failed scrape, want once", unhandled.Emits)
	}
	if outcome := collector.outcome(cmdStatisticGetAll); !outcome.metricsMissing() {
		t.Errorf("statistic-get-all went %+v, want failed", outcome)
	}
}

func TestStatisticsNotExportedAreNotReportedAsUnmapped(t *testing.T) {
	// Not exported and unmapped mean different things to a reader: one is a
	// considered omission, the other is drift in Kea. A regression that
	// reclassified the keys not exported would show up here and nowhere
	// else.

	// Arrange
	unhandled := &collecttest.KeyRecorder{}
	collector := statisticsCollectorCountingIn(unhandled, keatest.Arguments(t, keatest.StatisticGetAllWithFailures321))
	// The key set rather than the count: a count stays green when one key is
	// reclassified and another appears. The capture has several subnets, so
	// each key is masked to its listed form and compared once.
	want := slices.Sorted(slices.Values(collecttest.UnmappedStatistics))

	// Act
	promtest.CollectAll(collector)

	// Assert
	var got []string
	for _, key := range unhandled.Keys {
		got = append(got, collecttest.MaskIndexes(key))
	}
	slices.Sort(got)
	got = slices.Compact(got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("unmapped set is\n  %v\nwant\n  %v", got, want)
	}
}

func TestAllocationFailureMetricsAgainstAFailingServer(t *testing.T) {
	// The captured healthy server cannot cover this: it has no allocation
	// failures to report (docs/explanation/metrics.md, "Allocation failures
	// are two metrics"). This capture is of the compatibility check's Kea
	// after failures under every scope and cause, and both partitions sum
	// to the same real total (6), which is the property the two-metric
	// split exists to preserve.

	// Arrange: the scraper and the expected exposition. The Act is the Gather
	// inside CollectAndCompare below, which is where an arity mismatch would
	// surface the way it does in production: a panic that Gather recovers
	// and returns as an error.
	collector := statisticsCollectorOf(keatest.Arguments(t, keatest.StatisticGetAllWithFailures321))
	expected := `
# HELP kea_dhcp4_allocation_failures_by_cause_total Server-wide address allocation failures by cause. A second true partition of the SAME failures: no-pools and attempts-exhausted also sum to the total, so do not add this to kea_dhcp4_allocation_failures_by_scope_total.
# TYPE kea_dhcp4_allocation_failures_by_cause_total counter
kea_dhcp4_allocation_failures_by_cause_total{cause="attempts-exhausted"} 4
kea_dhcp4_allocation_failures_by_cause_total{cause="no-pools"} 2
# HELP kea_dhcp4_allocation_failures_by_scope_total Server-wide address allocation failures by where the client was looked up. A true partition: shared-network and subnet sum to the total.
# TYPE kea_dhcp4_allocation_failures_by_scope_total counter
kea_dhcp4_allocation_failures_by_scope_total{scope="shared-network"} 2
kea_dhcp4_allocation_failures_by_scope_total{scope="subnet"} 4
`
	// The golden fixes every value, so the two partitions summing equal
	// (2+4 == 4+2) is pinned by it.

	// Act + Assert
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected),
		"kea_dhcp4_allocation_failures_by_scope_total",
		"kea_dhcp4_allocation_failures_by_cause_total"); err != nil {
		t.Errorf("allocation failure metrics: %v", err)
	}
}

func TestAllocationFailureSeriesExistOnAHealthyServer(t *testing.T) {
	// A healthy server must still export the allocation-failure series, or an
	// alert cannot tell "no failures" from "exporter broken"
	// (docs/explanation/metrics.md, "Per-subnet allocation failures start at
	// 0").
	//
	// The real capture is a healthy server, so it is the right evidence.

	// Arrange
	collector := statisticsCollectorOf(keatest.Arguments(t, keatest.StatisticGetAll))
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

// subnetAllocationFailureFamilies are the per-subnet allocation-failure
// families.
var subnetAllocationFailureFamilies = []string{
	"kea_dhcp4_allocation_failures_by_subnet_and_cause_total",
	"kea_dhcp4_allocation_failures_by_subnet_and_scope_total",
}

// subnetAllocationFailureExposition is the text exposition of the
// per-subnet allocation-failure families, with their help, for the series
// written in byCause and byScope, each a line without its metric name, such
// as `{cause="no-pools",subnet="1"} 0`.
func subnetAllocationFailureExposition(byCause, byScope []string) string {
	var text strings.Builder
	text.WriteString(`# HELP kea_dhcp4_allocation_failures_by_subnet_and_cause_total The same address allocation failures as kea_dhcp4_allocation_failures_by_cause_total, by subnet: never add the two, nor this to kea_dhcp4_allocation_failures_by_subnet_and_scope_total, a second partition of the same failures. Each cause of a configured subnet Kea has counted no failure under is exported at 0 by default. A failure in a shared network counts against one of its subnets, which can change from one failure to the next, so sum them over the network.
# TYPE kea_dhcp4_allocation_failures_by_subnet_and_cause_total counter
`)
	for _, series := range byCause {
		text.WriteString("kea_dhcp4_allocation_failures_by_subnet_and_cause_total" + series + "\n")
	}
	text.WriteString(`# HELP kea_dhcp4_allocation_failures_by_subnet_and_scope_total The same address allocation failures as kea_dhcp4_allocation_failures_by_scope_total, by subnet: never add the two. Each scope of a configured subnet Kea has counted no failure under is exported at 0 by default. A failure in a shared network counts against one of its subnets, which can change from one failure to the next, so sum them over the network.
# TYPE kea_dhcp4_allocation_failures_by_subnet_and_scope_total counter
`)
	for _, series := range byScope {
		text.WriteString("kea_dhcp4_allocation_failures_by_subnet_and_scope_total" + series + "\n")
	}
	return text.String()
}

func TestAHealthyServerExportsEachConfiguredSubnetsAllocationFailuresAtZero(t *testing.T) {
	// Kea reports a subnet's allocation failures only from its first, so
	// without a 0 a healthy server has no per-subnet series and an alert
	// cannot tell "no failures" from "exporter broken"
	// (docs/explanation/metrics.md, "Per-subnet allocation failures start at
	// 0").
	// A zero is the exporter's, not drift, so it is not noted as unhandled.

	// Arrange: the real capture, a healthy server with subnet 1 configured.
	unhandled := &collecttest.KeyRecorder{}
	collector := statisticsCollectorCountingIn(unhandled, keatest.Arguments(t, keatest.StatisticGetAll))
	expected := subnetAllocationFailureExposition(
		[]string{`{cause="attempts-exhausted",subnet="1"} 0`, `{cause="no-pools",subnet="1"} 0`},
		[]string{`{scope="shared-network",subnet="1"} 0`, `{scope="subnet",subnet="1"} 0`})

	// Act + Assert: the Act is the Gather inside CollectAndCompare.
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected), subnetAllocationFailureFamilies...); err != nil {
		t.Errorf("per-subnet allocation failures on a healthy server: %v", err)
	}
	if len(unhandled.Keys) != 0 {
		t.Errorf("noted %q as unhandled, want nothing: a zero is not drift", unhandled.Keys)
	}
}

func TestPerSubnetAllocationFailuresAreExportedAsKeaCountsThem(t *testing.T) {
	// Each subnet is exported at Kea's values where Kea counted a failure,
	// and at 0 for each other scope and cause of a configured subnet, each
	// partition summing over subnets to its server-wide metric, as
	// TestAllocationFailureMetricsAgainstAFailingServer pins it (2+1+1 == 4
	// attempts exhausted, 1+1 == 2 in the shared network); the by-class
	// count is not exported (docs/explanation/metrics.md, "Allocation
	// failures are two metrics").

	// Arrange: the capture of the compatibility check's Kea after failures:
	// subnet 1 full, subnet 5 without pools, and the shared network of
	// subnets 3 and 4 full, its failures counted against each.
	collector := statisticsCollectorOf(keatest.Arguments(t, keatest.StatisticGetAllWithFailures321))
	expected := subnetAllocationFailureExposition(
		[]string{
			`{cause="attempts-exhausted",subnet="1"} 2`, `{cause="attempts-exhausted",subnet="2"} 0`,
			`{cause="attempts-exhausted",subnet="3"} 1`, `{cause="attempts-exhausted",subnet="4"} 1`,
			`{cause="attempts-exhausted",subnet="5"} 0`,
			`{cause="no-pools",subnet="1"} 0`, `{cause="no-pools",subnet="2"} 0`, `{cause="no-pools",subnet="3"} 0`,
			`{cause="no-pools",subnet="4"} 0`, `{cause="no-pools",subnet="5"} 2`,
		},
		[]string{
			`{scope="shared-network",subnet="1"} 0`, `{scope="shared-network",subnet="2"} 0`,
			`{scope="shared-network",subnet="3"} 1`, `{scope="shared-network",subnet="4"} 1`,
			`{scope="shared-network",subnet="5"} 0`,
			`{scope="subnet",subnet="1"} 2`, `{scope="subnet",subnet="2"} 0`, `{scope="subnet",subnet="3"} 0`,
			`{scope="subnet",subnet="4"} 0`, `{scope="subnet",subnet="5"} 2`,
		})

	// Act + Assert: the Act is the Gather inside CollectAndCompare.
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected), subnetAllocationFailureFamilies...); err != nil {
		t.Errorf("per-subnet allocation failures: %v", err)
	}
}

func TestOnlyTheFailuresKeaLeavesOutAreZeroed(t *testing.T) {
	// Kea's value wins over a zero, and a key Kea reports with no value is
	// left out as any mapped statistic with no value is
	// (TestAMappedStatisticWithNoValueIsLeftOutNotUnhandled), not exported
	// as a confident 0.

	// Arrange: the real capture, its subnet 1 with failures by scope and
	// cause counted, and the no-pools cause reported with no value.
	collector := statisticsCollectorOf(derivedStatistics(t, func(stats map[string]any) {
		stats["subnet[1].v4-allocation-fail-subnet"] = keaSamples(2)
		stats["subnet[1].v4-allocation-fail"] = keaSamples(2)
		stats["subnet[1].v4-allocation-fail-no-pools"] = []any{}
	}))
	expected := subnetAllocationFailureExposition(
		[]string{`{cause="attempts-exhausted",subnet="1"} 2`},
		[]string{`{scope="shared-network",subnet="1"} 0`, `{scope="subnet",subnet="1"} 2`})

	// Act + Assert: the Act is the Gather inside CollectAndCompare.
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected), subnetAllocationFailureFamilies...); err != nil {
		t.Errorf("per-subnet allocation failures: %v", err)
	}
}

func TestARemovedSubnetsFailuresAreExportedButNeverZeroed(t *testing.T) {
	// Kea keeps a removed subnet's failure counts until it restarts, real
	// counts that keep the per-subnet sums equal to the server-wide ones,
	// so they are exported as Kea reports them; but a subnet Kea no longer
	// configures gets no zero, or a removal would add series
	// (docs/explanation/metrics.md, "A removed subnet's assigned gauge is
	// left out").

	// Arrange: the real capture, its subnet 1 configured, and subnet 2
	// removed after a failure.
	collector := statisticsCollectorOf(derivedStatistics(t, func(stats map[string]any) {
		stats["subnet[2].v4-allocation-fail-subnet"] = keaSamples(5)
		stats["subnet[2].v4-allocation-fail"] = keaSamples(5)
	}))
	expected := subnetAllocationFailureExposition(
		[]string{`{cause="attempts-exhausted",subnet="1"} 0`, `{cause="attempts-exhausted",subnet="2"} 5`, `{cause="no-pools",subnet="1"} 0`},
		[]string{`{scope="shared-network",subnet="1"} 0`, `{scope="subnet",subnet="1"} 0`, `{scope="subnet",subnet="2"} 5`})

	// Act + Assert: the Act is the Gather inside CollectAndCompare.
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected), subnetAllocationFailureFamilies...); err != nil {
		t.Errorf("per-subnet allocation failures: %v", err)
	}
}

func TestWithZerosOffOnlyTheFailuresKeaReportsAreExported(t *testing.T) {
	// --allocation-failure-zeros=false exports only what Kea reports, for
	// a server whose many subnets make the zeros costly; a failure Kea
	// counts is still exported.

	// Arrange: the real capture, its subnet 1 configured with no failure,
	// and a subnet 2 configured with one.
	options := StatisticsOptions{OmitAllocationFailureZeros: true}
	collector := statisticsCollectorWith(options, &collecttest.KeyRecorder{}, derivedStatistics(t, func(stats map[string]any) {
		stats["subnet[2].total-addresses"] = keaSamples(11)
		stats["subnet[2].v4-allocation-fail-subnet"] = keaSamples(1)
		stats["subnet[2].v4-allocation-fail"] = keaSamples(1)
	}))
	expected := subnetAllocationFailureExposition(
		[]string{`{cause="attempts-exhausted",subnet="2"} 1`},
		[]string{`{scope="subnet",subnet="2"} 1`})

	// Act + Assert: the Act is the Gather inside CollectAndCompare.
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected), subnetAllocationFailureFamilies...); err != nil {
		t.Errorf("per-subnet allocation failures with the zeros off: %v", err)
	}
}

func TestDropReasonsSumToTheDropTotal(t *testing.T) {
	// The drop reasons sum to the drop total (docs/explanation/metrics.md,
	// "Drop reasons and the drop total"), so the two must agree. If they
	// diverge, either Kea changed or a reason is mapped onto the wrong metric.
	//
	// Each capture is evidence about Kea, the failures capture with a drop
	// for a reason the first leaves at zero.
	for _, name := range []string{keatest.StatisticGetAll, keatest.StatisticGetAllWithFailures321} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			collector := statisticsCollectorOf(keatest.Arguments(t, name))

			// Act: one scrape, since the invariant holds within a scrape.
			families := promtest.Gather(t, collector)
			total := promtest.SumOf(families, "kea_dhcp4_packets_dropped_total")
			reasons := promtest.SumOf(families, "kea_dhcp4_packets_dropped_by_reason_total")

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
	collector := statisticsCollectorOf(keatest.Arguments(t, keatest.StatisticGetAll))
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
	collector := statisticsCollectorOf(keatest.Arguments(t, keatest.StatisticGetAllStandby))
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
	if outcome := collector.outcome(cmdStatisticGetAll); outcome.kind != succeeded {
		t.Errorf("scraping a healthy standby went %+v, want succeeded", outcome)
	}
}

func TestStandbyExportsBothLeaseCounterLevelsAsKeaReportsThem(t *testing.T) {
	// The standby reloaded its configuration after it started, so its
	// per-subnet reclaimed leases restarted from 0 while the server-wide count
	// kept going: 56 against 34 (docs/explanation/metrics.md, "Counters Kea
	// resets on reconfiguration"). Both are exported as Kea reports them.

	// Arrange
	collector := statisticsCollectorOf(keatest.Arguments(t, keatest.StatisticGetAllStandby))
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
