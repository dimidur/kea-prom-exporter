package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

// Tests for statmap.go: the statistic-name mapping.

func TestClassifyStat(t *testing.T) {
	// classifyStat is a pure function of the key, so the mapping can be pinned
	// exhaustively without constructing a collector or a fake Kea, which a
	// branch chain inside an emitter cannot be.
	cases := []struct {
		name       string
		key        string
		wantID     statID
		wantLabels []string
	}{
		{"subnet assigned", "subnet[1].assigned-addresses", statAddressesAssigned, []string{"1"}},
		{"subnet capacity", "subnet[1].total-addresses", statAddressesCapacity, []string{"1"}},
		{"multi-digit subnet id", "subnet[42].assigned-addresses", statAddressesAssigned, []string{"42"}},

		// docs/explanation/metrics.md, "Totals of other series are not
		// exported".
		{"per-pool is ignored", "subnet[1].pool[0].assigned-addresses", statIgnored, nil},

		// docs/explanation/metrics.md, "Totals of other series are not
		// exported".
		{"received aggregate is ignored", "pkt4-received", statIgnored, nil},
		{"sent aggregate is ignored", "pkt4-sent", statIgnored, nil},

		{"packet received", "pkt4-discover-received", statPacketsReceived, []string{"discover"}},
		{"packet sent", "pkt4-ack-sent", statPacketsSent, []string{"ack"}},
		// A multi-word op keeps its internal hyphens; only the direction
		// suffix is stripped.
		{"multi-hyphen op", "pkt4-lease-query-received", statPacketsReceived, []string{"lease-query"}},

		{"unknown global", "some-future-statistic", statUnmapped, nil},
		{"unknown subnet suffix", "subnet[1].some-future-thing", statUnmapped, nil},
		{"unknown pkt4 shape", "pkt4-some-future-counter", statUnmapped, nil},
		{"empty key", "", statUnmapped, nil},

		// Malformed shapes must be reported, not skipped: they mean Kea
		// emitted something this parser does not understand.
		{"subnet with no closing bracket", "subnet[1.assigned-addresses", statUnmapped, nil},
		{"subnet truncated after bracket", "subnet[1]", statUnmapped, nil},
		{"subnet with no dot after the bracket", "subnet[1]_assigned-addresses", statUnmapped, nil},
		{"pool-like key with no dot after the bracket", "subnet[1]_pool[0].assigned-addresses", statUnmapped, nil},
		{"subnet id containing a bracket", "subnet[1]].assigned-addresses", statUnmapped, nil},

		// An empty subnet id still yields one label, because the descriptor
		// has one either way; passing zero would panic in Gather.
		{"empty subnet id", "subnet[].assigned-addresses", statAddressesAssigned, []string{""}},

		// docs/explanation/metrics.md, "Totals of other series are not
		// exported".
		{"global assigned is the subnet sum", "assigned-addresses", statIgnored, nil},
		{"global declined is the subnet sum", "declined-addresses", statIgnored, nil},

		// docs/explanation/metrics.md, "Allocation failures are two metrics".
		{"alloc fail scope shared-network", "v4-allocation-fail-shared-network", statAllocFailByScope, []string{"shared-network"}},
		{"alloc fail scope subnet", "v4-allocation-fail-subnet", statAllocFailByScope, []string{"subnet"}},
		{"alloc fail cause no-pools", "v4-allocation-fail-no-pools", statAllocFailByCause, []string{"no-pools"}},
		{"alloc fail cause exhausted", "v4-allocation-fail", statAllocFailByCause, []string{"attempts-exhausted"}},
		{"per-subnet alloc fail duplicates the global", "subnet[1].v4-allocation-fail", statIgnored, nil},

		// docs/explanation/metrics.md, "Allocation failures are two metrics".
		{"alloc fail classes is not exported", "v4-allocation-fail-classes", statIgnored, nil},

		{"declined per subnet", "subnet[1].declined-addresses", statAddressesDeclined, []string{"1"}},

		// docs/explanation/metrics.md, "Counters Kea resets on
		// reconfiguration".
		{"server-wide assignments", "cumulative-assigned-addresses", statAssignments, nil},
		{"assignments per subnet", "subnet[1].cumulative-assigned-addresses", statAssignmentsBySubnet, []string{"1"}},
		{"server-wide reclaimed leases", "reclaimed-leases", statLeasesReclaimed, nil},
		{"reclaimed leases per subnet", "subnet[1].reclaimed-leases", statLeasesReclaimedBySubnet, []string{"1"}},
		{"server-wide reclaimed declined", "reclaimed-declined-addresses", statDeclinedReclaimed, nil},
		{"reclaimed declined per subnet", "subnet[1].reclaimed-declined-addresses", statDeclinedReclaimedBySubnet, []string{"1"}},
		{"lease reuses per subnet", "subnet[1].v4-lease-reuses", statLeaseReuses, []string{"1"}},
		{"reservation conflicts per subnet", "subnet[1].v4-reservation-conflicts", statReservationConflicts, []string{"1"}},

		// docs/explanation/metrics.md, "Totals of other series are not
		// exported".
		{"global lease reuses is the subnet sum", "v4-lease-reuses", statIgnored, nil},
		{"global reservation conflicts is the subnet sum", "v4-reservation-conflicts", statIgnored, nil},

		// docs/explanation/metrics.md, "Drop reasons and the drop total".
		{"drop total", "pkt4-receive-drop", statPacketsDropped, nil},
		{"drop reason queue-full", "pkt4-queue-full", statDropReason, []string{"queue-full"}},
		{"rfc-violation is a drop reason too", "pkt4-rfc-violation", statDropReason, []string{"rfc-violation"}},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			key := testCase.key

			// Act
			id, labels := classifyStat(key)

			// Assert
			if id != testCase.wantID {
				t.Errorf("classifyStat(%q) id = %v, want %v", key, id, testCase.wantID)
			}
			if !reflect.DeepEqual(labels, testCase.wantLabels) {
				t.Errorf("classifyStat(%q) labels = %#v, want %#v", key, labels, testCase.wantLabels)
			}
		})
	}
}

// mappedIDs derives the set of statIDs the classifier can actually return,
// from the tables themselves. Restated by hand, the set and the tables would
// have to be edited together, which is the coupling the test exists to catch.
func mappedIDs() map[statID]struct{} {
	ids := map[statID]struct{}{}
	for _, table := range []map[string]statTarget{exactStats, subnetStats, packetStats} {
		for _, target := range table {
			if target.id == statUnmapped || target.id == statIgnored {
				continue
			}
			ids[target.id] = struct{}{}
		}
	}
	return ids
}

func TestEveryMappedStatIDHasADescriptor(t *testing.T) {
	// A table row pointing at an ID with no descriptor makes the statistic
	// silently unmapped, which reads as Kea drift rather than as the exporter
	// bug it is.

	// Arrange
	set := newDescriptors()

	// Act
	metrics := set.statMetrics()

	// Assert
	for id := range mappedIDs() {
		metric, ok := metrics[id]
		if !ok {
			t.Errorf("statID %v is reachable from a table but has no descriptor", id)
			continue
		}
		if metric.desc == nil {
			t.Errorf("statID %v has a nil descriptor", id)
		}
	}
	for id := range metrics {
		if _, ok := mappedIDs()[id]; !ok {
			t.Errorf("statID %v has a descriptor but no table row can produce it", id)
		}
	}
}

func TestLabelArityMatchesTheDescriptor(t *testing.T) {
	// MustNewConstMetric panics when the label count disagrees with the
	// descriptor, which fails every scrape that reaches the statistic rather
	// than producing one bad metric. Checked here so a statistic absent from
	// the fixture is covered too.

	metrics := newDescriptors().statMetrics()
	probes := map[statID]string{
		statAddressesAssigned:         "subnet[1].assigned-addresses",
		statAddressesCapacity:         "subnet[1].total-addresses",
		statPacketsReceived:           "pkt4-discover-received",
		statPacketsSent:               "pkt4-ack-sent",
		statAddressesDeclined:         "subnet[1].declined-addresses",
		statPacketsDropped:            "pkt4-receive-drop",
		statDropReason:                "pkt4-queue-full",
		statAllocFailByScope:          "v4-allocation-fail-subnet",
		statAllocFailByCause:          "v4-allocation-fail",
		statAssignments:               "cumulative-assigned-addresses",
		statAssignmentsBySubnet:       "subnet[1].cumulative-assigned-addresses",
		statLeasesReclaimed:           "reclaimed-leases",
		statLeasesReclaimedBySubnet:   "subnet[1].reclaimed-leases",
		statDeclinedReclaimed:         "reclaimed-declined-addresses",
		statDeclinedReclaimedBySubnet: "subnet[1].reclaimed-declined-addresses",
		statLeaseReuses:               "subnet[1].v4-lease-reuses",
		statReservationConflicts:      "subnet[1].v4-reservation-conflicts",
	}

	t.Run("every mapped statID has a probe", func(t *testing.T) {
		// Arrange
		mapped := slices.Collect(maps.Keys(metrics))

		// Act
		var withoutProbe []statID
		for _, id := range mapped {
			if _, ok := probes[id]; !ok {
				withoutProbe = append(withoutProbe, id)
			}
		}

		// Assert
		if len(withoutProbe) != 0 {
			t.Errorf("statIDs %v have no probe key; add one each so their arity is checked", withoutProbe)
		}
	})

	for id, key := range probes {
		t.Run(key, func(t *testing.T) {
			// Arrange
			metric, mapped := metrics[id]
			if !mapped {
				t.Fatalf("probe for %v, which has no descriptor", id)
			}

			// Act
			gotID, labels := classifyStat(key)

			// Assert
			if gotID != id {
				t.Fatalf("probe %q classifies as %v, want %v", key, gotID, id)
			}
			// Ask client_golang directly rather than parsing Desc.String():
			// NewConstMetric returns exactly the error MustNewConstMetric
			// panics on, so this is the real failure mode rather than a
			// rendering of it.
			if _, err := prometheus.NewConstMetric(metric.desc, metric.typ, 0, labels...); err != nil {
				t.Errorf("%q yields labels %#v that its descriptor rejects: %v", key, labels, err)
			}
		})
	}
}

func TestTablesAndClassifierAgree(t *testing.T) {
	// The tables are the documented extension point, so a row the classifier
	// cannot reach would be quietly inert. Each subtest pins one table.
	//
	// The exact names' labels are written out rather than read back from
	// exactStats, which would make the assertion a restatement of the code
	// under test.
	pinnedLabels := map[string][]string{
		"pkt4-receive-drop":                 nil,
		"pkt4-queue-full":                   {"queue-full"},
		"pkt4-rfc-violation":                {"rfc-violation"},
		"pkt4-not-for-us":                   {"not-for-us"},
		"pkt4-duplicate":                    {"duplicate"},
		"pkt4-limit-exceeded":               {"limit-exceeded"},
		"v4-allocation-fail":                {"attempts-exhausted"},
		"v4-allocation-fail-no-pools":       {"no-pools"},
		"v4-allocation-fail-shared-network": {"shared-network"},
		"v4-allocation-fail-subnet":         {"subnet"},
		"pkt4-parse-failed":                 {"parse-failed"},
		"pkt4-processing-failed":            {"processing-failed"},
		"pkt4-service-disabled":             {"service-disabled"},
		"pkt4-admin-filtered":               {"admin-filtered"},
	}

	t.Run("exact names carry their pinned labels", func(t *testing.T) {
		// Arrange
		keys := slices.Collect(maps.Keys(pinnedLabels))

		// Act
		labelsFor := map[string][]string{}
		for _, key := range keys {
			_, labelsFor[key] = classifyStat(key)
		}

		// Assert
		for key, want := range pinnedLabels {
			if !reflect.DeepEqual(labelsFor[key], want) {
				t.Errorf("classifyStat(%q) labels = %#v, want %#v", key, labelsFor[key], want)
			}
		}
	})

	t.Run("every exact name is reachable", func(t *testing.T) {
		// Arrange
		keys := slices.Collect(maps.Keys(exactStats))

		// Act
		classified := map[string]statID{}
		for _, key := range keys {
			classified[key], _ = classifyStat(key)
		}

		// Assert
		for key, target := range exactStats {
			if classified[key] != target.id {
				t.Errorf("exactStats[%q] = %v but classifyStat returns %v", key, target.id, classified[key])
			}
		}
	})

	t.Run("every labelled exact name is pinned", func(t *testing.T) {
		// Arrange: without this, a new row can be added with no expectation
		// and its label is then free to be wrong.
		rows := exactStats

		// Act
		var unpinned []string
		for key, target := range rows {
			if _, pinned := pinnedLabels[key]; len(target.extra) > 0 && !pinned {
				unpinned = append(unpinned, key)
			}
		}

		// Assert
		if len(unpinned) != 0 {
			t.Errorf("exactStats rows %v carry labels but nothing pins them", unpinned)
		}
	})

	t.Run("returned labels do not alias the tables", func(t *testing.T) {
		// Arrange: checking for corruption via append cannot fail: every
		// `extra` is a composite literal with len == cap, and append on a full
		// slice always reallocates. Compare the backing arrays instead, which
		// goes red the moment the clone is removed.
		const key = "pkt4-queue-full"
		target := exactStats[key]

		// Act
		_, labels := classifyStat(key)

		// Assert
		if len(labels) == 0 || len(target.extra) == 0 {
			t.Fatalf("expected %q to carry a label", key)
		}
		if &labels[0] == &target.extra[0] {
			t.Error("classifyStat returned the package table's own backing array")
		}
	})

	for suffix, want := range subnetStats {
		t.Run("subnet suffix "+suffix, func(t *testing.T) {
			// Arrange: exactly one label, the subnet id, or none for an
			// ignored row. These rows carry no extras, so a looser check
			// would let a stray label through.
			const subnetID = "7"
			key := "subnet[" + subnetID + "]." + suffix
			wantLabels := []string{subnetID}
			if want.id == statIgnored {
				wantLabels = nil
			}

			// Act
			got, labels := classifyStat(key)

			// Assert
			if got != want.id {
				t.Errorf("subnetStats[%q] = %v but classifyStat(%q) returns %v", suffix, want.id, key, got)
			}
			if !reflect.DeepEqual(labels, wantLabels) {
				t.Errorf("classifyStat(%q) labels = %#v, want %#v", key, labels, wantLabels)
			}
		})
	}

	for suffix, want := range packetStats {
		t.Run("packet suffix "+suffix, func(t *testing.T) {
			// Arrange: the operation is the only label these carry.
			const operation = "discover"
			key := "pkt4-" + operation + suffix
			wantLabels := []string{operation}

			// Act
			got, labels := classifyStat(key)

			// Assert
			if got != want.id {
				t.Errorf("packetStats[%q] = %v but classifyStat(%q) returns %v", suffix, want.id, key, got)
			}
			if !reflect.DeepEqual(labels, wantLabels) {
				t.Errorf("classifyStat(%q) labels = %#v, want exactly the operation", key, labels)
			}
		})
	}
}

func TestAllocationFailureMetricsAgainstAFailingServer(t *testing.T) {
	// The captured fixture cannot cover this: a healthy server has no
	// allocation failures to report (docs/explanation/metrics.md, "Allocation
	// failures are two metrics"). This fixture is derived from the real capture
	// and constructed so both partitions sum to the same real total (10), which
	// is the property the two-metric split exists to preserve.

	// Arrange: the collector and the expected exposition. The Act is the
	// Gather inside CollectAndCompare below, which is where an arity mismatch
	// would surface the way it does in production: a panic that Gather
	// recovers and returns as an error.
	kea := newFakeKea(fixture(t, "statistic-get-all-with-failures.json"), fixture(t, "status-get.json"))
	collector := newCollector(kea, testReport(quietLogger))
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

func TestFixtureCarriesThePerSubnetAllocationFailKeys(t *testing.T) {
	// The derived fixture exists for the subnet[N].v4-allocation-fail* keys,
	// which a healthy capture lacks (docs/explanation/metrics.md, "Allocation
	// failures are two metrics"). They are deliberately ignored rather than
	// exported, so nothing in the output would notice if they vanished from the
	// file; the fixture's own content has to be checked, as the per-pool guard
	// in collector_test.go does.

	// Arrange
	statistics := fixtureStatistics[json.RawMessage](t, "statistic-get-all-with-failures.json")

	// Act
	var perSubnetFailures int
	for key := range statistics {
		if strings.HasPrefix(key, "subnet[") && strings.Contains(key, "v4-allocation-fail") {
			perSubnetFailures++
		}
	}

	// Assert
	if perSubnetFailures != 5 {
		t.Errorf("fixture has %d subnet[N].v4-allocation-fail* keys, want 5; without them it covers nothing the real capture does not",
			perSubnetFailures)
	}
}

func TestIgnoredStatisticsAreNotReportedAsUnmapped(t *testing.T) {
	// statIgnored and statUnmapped mean different things to a reader: one
	// is a considered omission, the other is drift in Kea. A regression that
	// reclassified the ignored keys would show up here and nowhere else.

	// Arrange
	kea := newFakeKea(fixture(t, "statistic-get-all-with-failures.json"), fixture(t, "status-get.json"))
	logger, logs := capturingLogger(slog.LevelDebug)
	collector := newCollector(kea, testReport(logger))
	// The key set rather than the count: a count stays green when one key is
	// reclassified and another appears. The fixture has one subnet, so each
	// listed statistic is logged once.
	want := slices.Sorted(slices.Values(unmappedStatistics))

	// Act
	unhandled := sumFamily(t, collector, "kea_exporter_unhandled_statistics")

	// Assert
	var got []string
	for _, key := range loggedUnhandled(logs.String()) {
		got = append(got, unmappedForm(key))
	}
	slices.Sort(got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("unmapped set is\n  %v\nwant\n  %v", got, want)
	}
	if unhandled != float64(len(want)) {
		t.Errorf("kea_exporter_unhandled_statistics = %v but %d keys are tracked", unhandled, len(want))
	}
}

func TestTablesWithoutExtraSupportDoNotUseIt(t *testing.T) {
	// This guards the class, not the instance: classifySubnetStat and
	// classifyPacketStat deliberately ignore `extra`, so a row that sets one
	// would have its label silently dropped.

	// Arrange
	tables := map[string]map[string]statTarget{
		"subnetStats": subnetStats,
		"packetStats": packetStats,
	}

	// Act + Assert
	for name, table := range tables {
		for key, target := range table {
			if len(target.extra) != 0 {
				t.Errorf("%s[%q] sets extra=%#v, but its classifier does not consult it, so the label would be dropped silently. Add the handling with the row that needs it.",
					name, key, target.extra)
			}
		}
	}
}

func TestDropReasonsSumToTheDropTotal(t *testing.T) {
	// The drop reasons sum to the drop total (docs/explanation/metrics.md,
	// "Drop reasons and the drop total"), so the two must agree. If they
	// diverge, either Kea changed or a reason is mapped onto the wrong metric.
	//
	// The real capture is the evidence about Kea, and the derived one
	// exercises reasons the capture leaves at zero.
	for _, fixtureName := range []string{"statistic-get-all.json", "statistic-get-all-with-failures.json"} {
		t.Run(fixtureName, func(t *testing.T) {
			// Arrange
			name := fixtureName

			// Act + Assert: both live in the helper.
			assertDropReasonsSumToTotal(t, name)
		})
	}
}

// assertDropReasonsSumToTotal checks TestDropReasonsSumToTheDropTotal's
// invariant against one fixture.
func assertDropReasonsSumToTotal(t *testing.T, fixtureName string) {
	t.Helper()

	// Arrange
	kea := newFakeKea(fixture(t, fixtureName), fixture(t, "status-get.json"))
	collector := newCollector(kea, testReport(quietLogger))

	// Act: one scrape, since the invariant holds within a scrape.
	families := gather(t, collector)
	total := sumOf(families, "kea_dhcp4_packets_dropped_total")
	reasons := sumOf(families, "kea_dhcp4_packets_dropped_by_reason_total")

	// Assert
	if total == 0 {
		t.Fatal("fixture reports no drops; this guard would be vacuous")
	}
	if reasons != total {
		t.Errorf("drop reasons sum to %v but the total is %v; they must agree", reasons, total)
	}
}

func TestDropMetricsAgainstRealKeaOutput(t *testing.T) {
	// The evidence about Kea has to come from Kea. The real capture carries a
	// live instance of the invariant (pkt4-service-disabled 4 alongside
	// pkt4-receive-drop 4) and every drop reason: Kea reports each from
	// startup, at 0, so any capture has them all. Pinning the whole family
	// here is what catches a reason mapped to the wrong metric or spelled
	// wrong, which a fixture built to satisfy a sum cannot.

	// Arrange
	kea := healthyKea(t)
	collector := newCollector(kea, testReport(quietLogger))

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

func TestIgnoredStatisticsDoNotLogAnExporterBug(t *testing.T) {
	// resolveStat's statIgnored case is what keeps ignored statistics out of
	// the "exporter bug" branch: they have no descriptor, so without it each
	// would log an ERROR on every scrape while the metrics stayed identical.
	// Only the log can show it.

	// Arrange
	logger, logs := capturingLogger(slog.LevelError)
	kea := newFakeKea(fixture(t, "statistic-get-all-with-failures.json"), fixture(t, "status-get.json"))
	collector := newCollector(kea, testReport(logger))

	// Act
	collectAll(collector)

	// Assert
	if strings.Contains(logs.String(), "exporter bug") {
		t.Errorf("a clean scrape logged an exporter bug; ignored statistics are reaching the no-descriptor branch:\n%s", logs.String())
	}
	if logs.Len() != 0 {
		t.Errorf("a clean scrape logged at error level:\n%s", logs.String())
	}
}

func TestFixturesKeepKeasSampleShape(t *testing.T) {
	// Kea records one sample per increment, capped at 20, newest first. The
	// derived fixture was hand-checked against that rule once; this keeps it
	// true through the next edit, which is the point at which a fixture
	// quietly stops resembling the daemon.
	for _, name := range []string{"statistic-get-all.json", "statistic-get-all-with-failures.json"} {
		t.Run(name, func(t *testing.T) {
			// Arrange: the exceptions are gauges, inherited unmodified from
			// the real capture, where they also break the rule; then the
			// fixture's samples.
			gauges := map[string]bool{
				"subnet[1].pool[0].assigned-addresses": true,
				"subnet[1].pool[0].total-addresses":    true,
				"subnet[1].total-addresses":            true,
				"declined-addresses":                   true,
			}
			samplesFor := func(value int) int { return min(value+1, 20) }
			statistics := fixtureStatistics[[][]json.RawMessage](t, name)

			// Act + Assert
			for key, samples := range statistics {
				if len(samples) == 0 {
					t.Errorf("%s: no samples", key)
					continue
				}
				var previous time.Time
				for i, sample := range samples {
					var stamp string
					if err := json.Unmarshal(sample[1], &stamp); err != nil {
						t.Errorf("%s sample %d: timestamp is not a string: %v", key, i, err)
						continue
					}
					at, err := time.Parse("2006-01-02 15:04:05.999999", stamp)
					if err != nil {
						t.Errorf("%s sample %d: unparseable timestamp %q", key, i, stamp)
						continue
					}
					if i > 0 && !at.Before(previous) {
						t.Errorf("%s sample %d: %v is not older than the previous sample %v; Kea reports newest first",
							key, i, at, previous)
					}
					previous = at
				}

				if gauges[key] {
					continue
				}
				var value int
				if err := json.Unmarshal(samples[0][0], &value); err != nil || value < 0 {
					continue // a string (including a duration), a float, or a negative value
				}
				if len(samples) != samplesFor(value) {
					t.Errorf("%s has %d samples for value %d, want %d; Kea records one sample per increment capped at 20",
						key, len(samples), value, samplesFor(value))
				}
			}
		})
	}
}

func TestAllocationFailureSeriesExistOnAHealthyServer(t *testing.T) {
	// A healthy server must still export the allocation-failure series, or an
	// alert cannot tell "no failures" from "exporter broken"
	// (docs/explanation/metrics.md, "Allocation failures are two metrics").
	//
	// The real capture is a healthy server, so it is the right evidence.

	// Arrange
	kea := healthyKea(t)
	collector := newCollector(kea, testReport(quietLogger))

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

func TestUnmappedStatisticsAreLoggedOncePerKey(t *testing.T) {
	// noteUnhandled logs each unmapped statistic once, so it costs one line
	// for the process lifetime, not one per scrape. Logging it every time
	// would change no metric, since the map write is idempotent, so only the
	// log shows it.

	// Arrange
	logger, logs := capturingLogger(slog.LevelDebug)
	kea := driftedKea(t)
	collector := newCollector(kea, testReport(logger))

	// Act: repeated scrapes over the same statistics.
	const scrapes = 3
	for range scrapes {
		collectAll(collector)
	}

	// Assert
	logged := loggedUnhandled(logs.String())
	lines := len(logged)
	slices.Sort(logged)
	distinct := len(slices.Compact(logged))
	if lines != distinct {
		t.Errorf("logged %d unhandled-statistic lines for %d distinct keys over %d scrapes; it must be one per key, not one per scrape",
			lines, distinct, scrapes)
	}
	if distinct != len(futureStatistics) {
		t.Errorf("logged %d distinct unhandled statistics, want %d, one per unknown key", distinct, len(futureStatistics))
	}
}

func TestUnmappedStatisticsLogAtDebugNotHigher(t *testing.T) {
	// A Kea newer than the supported one can report many statistics this
	// exporter does not map, the per-subnet ones once per subnet. At info they
	// would bury anything that matters on every start.

	// Arrange
	logger, logs := capturingLogger(slog.LevelInfo)
	kea := driftedKea(t)
	collector := newCollector(kea, testReport(logger))

	// Act
	collectAll(collector)

	// Assert
	if strings.Contains(logs.String(), "unhandled statistic") {
		t.Errorf("unmapped statistics logged at info or higher:\n%s", logs.String())
	}
}

func TestMissingDescriptorIsAnExporterBugNotKeaDrift(t *testing.T) {
	// If classifyStat names an ID with no descriptor, that is a bug here, not
	// a statistic Kea added. Reporting it through
	// kea_exporter_unhandled_statistics would send the reader to look at the
	// wrong system, so it is logged as a bug and deliberately not counted.

	// A statistic's samples as Kea reports them, holding the value 1.
	oneSample := json.RawMessage(`[[1, "2026-08-02 20:04:57"]]`)

	t.Run("resolveStat names the missing descriptor", func(t *testing.T) {
		// Arrange: a descriptor table without the one the classifier routes
		// pkt4-discover-received to.
		stats := newDescriptors().statMetrics()
		delete(stats, statPacketsReceived)

		// Act
		resolved := resolveStat(stats, "pkt4-discover-received")

		// Assert
		if resolved.outcome != statMissingDescriptor || resolved.id != statPacketsReceived {
			t.Errorf("resolveStat = %+v, want statMissingDescriptor for statPacketsReceived", resolved)
		}
	})

	t.Run("a missing descriptor is logged and not counted", func(t *testing.T) {
		// Arrange
		logger, logs := capturingLogger(slog.LevelError)
		collector := newCollector(nil, testReport(logger))
		missing := resolvedStat{outcome: statMissingDescriptor, id: statPacketsReceived}
		emitted := make(chan prometheus.Metric, 1)
		wantLogged := []string{"exporter bug", "statistic=pkt4-discover-received", fmt.Sprintf("id=%d", int(statPacketsReceived))}

		// Act
		collector.emitResolved(emitted, "pkt4-discover-received", oneSample, missing)

		// Assert
		for _, want := range wantLogged {
			if !strings.Contains(logs.String(), want) {
				t.Errorf("log = %q, want it reported as an exporter bug naming the statistic and statID: %s", logs.String(), want)
			}
		}
		if len(emitted) != 0 {
			t.Error("a statistic with no descriptor emitted a metric")
		}
		if got := collector.unhandled.count(); got != 0 {
			t.Errorf("unhandled count = %d; an exporter bug must not be reported as Kea drift", got)
		}
	})

	t.Run("a resolvedStat nobody filled in is a bug, not a metric", func(t *testing.T) {
		// Arrange
		logger, logs := capturingLogger(slog.LevelError)
		collector := newCollector(nil, testReport(logger))
		emitted := make(chan prometheus.Metric, 1)

		// Act
		collector.emitResolved(emitted, "pkt4-discover-received", oneSample, resolvedStat{})

		// Assert
		if !strings.Contains(logs.String(), "exporter bug") {
			t.Errorf("an empty resolvedStat was not reported as an exporter bug:\n%s", logs.String())
		}
		if len(emitted) != 0 {
			t.Error("an empty resolvedStat emitted a metric")
		}
	})
}

func TestDropReasonsPartitionTheDropTotalOnRealCaptures(t *testing.T) {
	// The drop reasons sum to the total on every capture, real and derived,
	// including a hot-standby standby that drops every packet. Between
	// packets received and the typed counters, the only relation asserted is
	// that the typed counters never exceed packets received
	// (docs/explanation/metrics.md, "Drop reasons and the drop total").
	for _, name := range []string{
		"statistic-get-all.json",
		"statistic-get-all-with-failures.json",
		"statistic-get-all-standby.json",
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			reasons := []string{
				"pkt4-queue-full", "pkt4-parse-failed", "pkt4-processing-failed",
				"pkt4-service-disabled", "pkt4-admin-filtered", "pkt4-limit-exceeded",
				"pkt4-rfc-violation", "pkt4-not-for-us", "pkt4-duplicate",
			}
			statistics := fixtureStatistics[[][]json.RawMessage](t, name)
			value := func(key string) int {
				samples, ok := statistics[key]
				if !ok || len(samples) == 0 {
					return 0
				}
				var count int
				if err := json.Unmarshal(samples[0][0], &count); err != nil {
					t.Fatalf("%s: %v", key, err)
				}
				return count
			}
			dropTotal := value("pkt4-receive-drop")
			received := value("pkt4-received")

			// Act
			var summed int
			for _, reason := range reasons {
				summed += value(reason)
			}
			var typed int
			for key := range statistics {
				if key != "pkt4-received" && strings.HasPrefix(key, "pkt4-") && strings.HasSuffix(key, "-received") {
					typed += value(key)
				}
			}

			// Assert
			if summed != dropTotal {
				t.Errorf("drop reasons sum to %d, pkt4-receive-drop is %d; they must agree", summed, dropTotal)
			}
			if typed > received {
				t.Errorf("typed counters sum to %d but only %d packets were received", typed, received)
			}
		})
	}
}

func TestStandbyPeerFromALiveCapture(t *testing.T) {
	// Captured from the standby of a live hot-standby pair. Every packet it
	// receives is dropped by the HA hook as not-for-us, its scopes list is
	// empty, and remote.age is 0 while in-touch is true, which is what a
	// healthy just-contacted partner looks like, not a never-contacted one.
	// None of that appears in the primary's capture, and the age-0-but-in-touch
	// case is exactly what the in-touch gate was built for.

	// Arrange
	kea := newFakeKea(fixture(t, "statistic-get-all-standby.json"), fixture(t, "status-get-standby.json"))
	collector := newCollector(kea, testReport(quietLogger))

	expected := `
# HELP kea_dhcp4_ha_enabled 1 when Kea reports an HA relationship, 0 when the HA hook is not loaded.
# TYPE kea_dhcp4_ha_enabled gauge
kea_dhcp4_ha_enabled 1
# HELP kea_dhcp4_ha_local_state_info HA state of this peer (info-metric; value always 1; state in label).
# TYPE kea_dhcp4_ha_local_state_info gauge
kea_dhcp4_ha_local_state_info{mode="hot-standby",peer="kea-primary",relationship="kea-primary",role="standby",state="hot-standby"} 1
# HELP kea_dhcp4_ha_partner_in_touch 1 once Kea has a state for the HA partner, including unavailable after a failed heartbeat, else 0.
# TYPE kea_dhcp4_ha_partner_in_touch gauge
kea_dhcp4_ha_partner_in_touch{peer="kea-primary",relationship="kea-primary"} 1
# HELP kea_dhcp4_ha_partner_last_contact_seconds Seconds since this peer's last successful heartbeat to the HA partner, or since the HA service started if none has succeeded. Absent until Kea has a state for the partner.
# TYPE kea_dhcp4_ha_partner_last_contact_seconds gauge
kea_dhcp4_ha_partner_last_contact_seconds{peer="kea-primary",relationship="kea-primary"} 0
`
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

	// Act + Assert: age 0 with in-touch true must be exported, not withheld:
	// the gate is on in-touch, not on the value being non-zero.
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected),
		"kea_dhcp4_ha_enabled", "kea_dhcp4_ha_local_state_info",
		"kea_dhcp4_ha_partner_in_touch", "kea_dhcp4_ha_partner_last_contact_seconds"); err != nil {
		t.Errorf("standby HA metrics: %v", err)
	}
	if err := testutil.CollectAndCompare(collector, strings.NewReader(drops),
		"kea_dhcp4_packets_dropped_by_reason_total", "kea_dhcp4_packets_dropped_total"); err != nil {
		t.Errorf("standby drop metrics: %v", err)
	}

	// The scrape is healthy: a standby dropping everything is doing its job.
	if got := testutil.ToFloat64(upOnly{collector}); got != 1 {
		t.Errorf("kea_up = %v scraping a healthy standby, want 1", got)
	}
}

func TestStandbyExportsBothLeaseCounterLevelsAsKeaReportsThem(t *testing.T) {
	// The standby reloaded its configuration after it started, so its
	// per-subnet reclaimed leases restarted from 0 while the server-wide count
	// kept going: 56 against 34 (docs/explanation/metrics.md, "Counters Kea
	// resets on reconfiguration"). Both are exported as Kea reports them.

	// Arrange
	kea := newFakeKea(fixture(t, "statistic-get-all-standby.json"), fixture(t, "status-get-standby.json"))
	collector := newCollector(kea, testReport(quietLogger))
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
