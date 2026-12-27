package collect

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for statistics_classify.go: how a Kea statistic name is read.

func TestEveryShapeOfStatisticKeyIsClassified(t *testing.T) {
	// classifyStatistic is a pure function of the key, so the mapping can be
	// pinned exhaustively without a scrape or a fake Kea, which a branch chain
	// inside a scraper cannot be.
	cases := []struct {
		name string
		key  string
		want statisticClassification
	}{
		{"subnet assigned", "subnet[1].assigned-addresses", exportedAs(metricAddressesAssigned, "1")},
		{"subnet capacity", "subnet[1].total-addresses", exportedAs(metricAddressesCapacity, "1")},
		{"multi-digit subnet id", "subnet[42].assigned-addresses", exportedAs(metricAddressesAssigned, "42")},

		// A metric of its own, beside the subnet's (docs/explanation/metrics.md,
		// "Totals of other series are not exported"); whether it is exported
		// is the scraper's option.
		{"per-pool assigned", "subnet[1].pool[0].assigned-addresses", exportedAs(metricAddressesAssignedByPool, "1", "0")},
		{"per-pool capacity under a pool-id", "subnet[2].pool[9].total-addresses", exportedAs(metricAddressesCapacityByPool, "2", "9")},

		// docs/explanation/metrics.md, "Totals of other series are not
		// exported".
		{"received aggregate is not exported", "pkt4-received", notExportedStatistic},
		{"sent aggregate is not exported", "pkt4-sent", notExportedStatistic},

		{"packet received", "pkt4-discover-received", exportedAs(metricPacketsReceived, "discover")},
		{"packet sent", "pkt4-ack-sent", exportedAs(metricPacketsSent, "ack")},
		// A multi-word op keeps its internal hyphens; only the direction
		// suffix is stripped.
		{"multi-hyphen op", "pkt4-lease-query-received", exportedAs(metricPacketsReceived, "lease-query")},

		{"unknown global", "some-future-statistic", unmappedStatistic},
		{"unknown subnet suffix", "subnet[1].some-future-thing", unmappedStatistic},
		{"unknown per-pool suffix", "subnet[1].pool[0].some-future-thing", unmappedStatistic},
		{"unknown pkt4 shape", "pkt4-some-future-counter", unmappedStatistic},
		{"empty key", "", unmappedStatistic},

		// Malformed shapes must be reported, not skipped: they mean Kea
		// emitted something this parser does not understand.
		{"subnet with no closing bracket", "subnet[1.assigned-addresses", unmappedStatistic},
		{"subnet truncated after bracket", "subnet[1]", unmappedStatistic},
		{"subnet with no dot after the bracket", "subnet[1]_assigned-addresses", unmappedStatistic},
		{"subnet with a known suffix straight after the bracket", "subnet[1]assigned-addresses", unmappedStatistic},
		{"pool-like key with no dot after the bracket", "subnet[1]_pool[0].assigned-addresses", unmappedStatistic},
		{"subnet id containing a bracket", "subnet[1]].assigned-addresses", unmappedStatistic},
		{"pool with no closing bracket", "subnet[1].pool[0.assigned-addresses", unmappedStatistic},
		{"pool truncated after bracket", "subnet[1].pool[0]", unmappedStatistic},
		{"pool with no dot after the bracket", "subnet[1].pool[0]_assigned-addresses", unmappedStatistic},
		{"pool with a known suffix straight after the bracket", "subnet[1].pool[0]total-addresses", unmappedStatistic},
		{"bracketed subnet suffix that is not a pool", "subnet[1].x].total-addresses", unmappedStatistic},

		// An empty subnet id still yields one label, because the descriptor
		// has one either way; passing zero would panic in Gather.
		{"empty subnet id", "subnet[].assigned-addresses", exportedAs(metricAddressesAssigned, "")},

		// docs/explanation/metrics.md, "Totals of other series are not
		// exported".
		{"global assigned is the subnet sum", "assigned-addresses", notExportedStatistic},
		{"global declined is the subnet sum", "declined-addresses", notExportedStatistic},

		// docs/explanation/metrics.md, "Allocation failures are two metrics".
		{"alloc fail scope shared-network", "v4-allocation-fail-shared-network", exportedAs(metricAllocFailByScope, "shared-network")},
		{"alloc fail scope subnet", "v4-allocation-fail-subnet", exportedAs(metricAllocFailByScope, "subnet")},
		{"alloc fail cause no-pools", "v4-allocation-fail-no-pools", exportedAs(metricAllocFailByCause, "no-pools")},
		{"alloc fail cause exhausted", "v4-allocation-fail", exportedAs(metricAllocFailByCause, "attempts-exhausted")},
		{"per-subnet alloc fail scope shared-network", "subnet[1].v4-allocation-fail-shared-network",
			exportedAs(metricAllocFailBySubnetAndScope, "1", "shared-network")},
		{"per-subnet alloc fail scope subnet", "subnet[1].v4-allocation-fail-subnet", exportedAs(metricAllocFailBySubnetAndScope, "1", "subnet")},
		{"per-subnet alloc fail cause no-pools", "subnet[1].v4-allocation-fail-no-pools", exportedAs(metricAllocFailBySubnetAndCause, "1", "no-pools")},
		{"per-subnet alloc fail cause exhausted", "subnet[1].v4-allocation-fail", exportedAs(metricAllocFailBySubnetAndCause, "1", "attempts-exhausted")},
		{"per-subnet alloc fail classes is not exported", "subnet[1].v4-allocation-fail-classes", notExportedStatistic},

		// docs/explanation/metrics.md, "Allocation failures are two metrics".
		{"alloc fail classes is not exported", "v4-allocation-fail-classes", notExportedStatistic},

		{"declined per subnet", "subnet[1].declined-addresses", exportedAs(metricAddressesDeclined, "1")},

		// docs/explanation/metrics.md, "Counters Kea resets on
		// reconfiguration".
		{"server-wide assignments", "cumulative-assigned-addresses", exportedAs(metricAssignments)},
		{"assignments per subnet", "subnet[1].cumulative-assigned-addresses", exportedAs(metricAssignmentsBySubnet, "1")},
		{"server-wide reclaimed leases", "reclaimed-leases", exportedAs(metricLeasesReclaimed)},
		{"reclaimed leases per subnet", "subnet[1].reclaimed-leases", exportedAs(metricLeasesReclaimedBySubnet, "1")},
		{"server-wide reclaimed declined", "reclaimed-declined-addresses", exportedAs(metricDeclinedReclaimed)},
		{"reclaimed declined per subnet", "subnet[1].reclaimed-declined-addresses", exportedAs(metricDeclinedReclaimedBySubnet, "1")},
		{"lease reuses per subnet", "subnet[1].v4-lease-reuses", exportedAs(metricLeaseReuses, "1")},
		{"reservation conflicts per subnet", "subnet[1].v4-reservation-conflicts", exportedAs(metricReservationConflicts, "1")},

		// docs/explanation/metrics.md, "Totals of other series are not
		// exported".
		{"global lease reuses is the subnet sum", "v4-lease-reuses", notExportedStatistic},
		{"global reservation conflicts is the subnet sum", "v4-reservation-conflicts", notExportedStatistic},

		// docs/explanation/metrics.md, "Drop reasons and the drop total".
		{"drop total", "pkt4-receive-drop", exportedAs(metricPacketsDropped)},
		{"drop reason queue-full", "pkt4-queue-full", exportedAs(metricDropReason, "queue-full")},
		{"rfc-violation is a drop reason too", "pkt4-rfc-violation", exportedAs(metricDropReason, "rfc-violation")},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			key := testCase.key

			// Act
			got := classifyStatistic(key)

			// Assert
			assertStatisticClassification(t, key, got, testCase.want)
		})
	}
}

func TestClassifiedStatisticsStopWhenTheCallerStops(t *testing.T) {
	// A range over an iterator that goes on yielding after its caller
	// breaks makes the runtime panic, so a caller that wanted only the
	// first configured subnet would crash the scrape.

	// Arrange
	stats := keatest.Statistics[json.RawMessage](t, keatest.StatisticGetAllPoolsReconfigured321)
	var read int

	// Act
	for range classifiedStatistics(stats, metricAddressesCapacity) {
		read++
		break
	}

	// Assert
	if read != 1 {
		t.Errorf("read %d statistics before breaking, want 1", read)
	}
}

func TestNoPacketSuffixEndsAnother(t *testing.T) {
	// classifyPacketStatistic tries the suffixes in map order, so a suffix
	// that ended another (-sent and -nak-sent) would classify a key one way or
	// the other at random.

	// Arrange
	suffixes := slices.Collect(maps.Keys(packetSuffixes))

	// Act
	var overlapping [][2]string
	for _, suffix := range suffixes {
		for _, other := range suffixes {
			if suffix != other && strings.HasSuffix(other, suffix) {
				overlapping = append(overlapping, [2]string{suffix, other})
			}
		}
	}

	// Assert
	if len(overlapping) != 0 {
		t.Errorf("packet suffixes overlap, each first one ending the second: %q; a key would classify at random", overlapping)
	}
}

// exportedAs is the classification of a statistic exported as metric with
// labels.
func exportedAs(metric *statisticMetric, labels ...string) statisticClassification {
	return statisticClassification{treatment: statisticTreatmentExported, metric: metric, labels: labels}
}

// mappedAs is the classification of a statistic of mapping: exported as its
// metric, labelled with leading and then its fixed labels, or not exported,
// with no labels, for a mapping with no metric.
func mappedAs(mapping statisticMapping, leading ...string) statisticClassification {
	if mapping.metric == nil {
		return notExportedStatistic
	}
	return exportedAs(mapping.metric, append(leading, mapping.fixedLabels...)...)
}

// assertStatisticClassification fails the test unless got is want: the same
// treatment, the same metric by identity, and the same labels.
func assertStatisticClassification(t *testing.T, key string, got, want statisticClassification) {
	t.Helper()
	if got.treatment != want.treatment || got.metric != want.metric {
		t.Errorf("classifyStatistic(%q) = treatment %v, metric %s; want treatment %v, metric %s",
			key, got.treatment, statisticMetricName(got.metric), want.treatment, statisticMetricName(want.metric))
	}
	if !reflect.DeepEqual(got.labels, want.labels) {
		t.Errorf("classifyStatistic(%q) labels = %#v, want %#v", key, got.labels, want.labels)
	}
}

// statisticMetricName is metric's name for a failure message, or says there
// is none.
func statisticMetricName(metric *statisticMetric) string {
	if metric == nil {
		return "none"
	}
	return metric.name
}

func TestTablesAndClassifierAgree(t *testing.T) {
	// The tables are the documented extension point, so an entry the
	// classifier cannot reach would be quietly inert. Each subtest pins one
	// table.
	//
	// The exact names' labels are written out rather than read back from
	// exactStatisticNames, which would make the assertion a restatement of
	// the code under test.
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
			labelsFor[key] = classifyStatistic(key).labels
		}

		// Assert
		for key, want := range pinnedLabels {
			if !reflect.DeepEqual(labelsFor[key], want) {
				t.Errorf("classifyStatistic(%q) labels = %#v, want %#v", key, labelsFor[key], want)
			}
		}
	})

	t.Run("every exact name is reachable", func(t *testing.T) {
		// Arrange
		keys := slices.Collect(maps.Keys(exactStatisticNames))

		// Act
		classified := map[string]statisticClassification{}
		for _, key := range keys {
			classified[key] = classifyStatistic(key)
		}

		// Assert
		for key, target := range exactStatisticNames {
			if got := classified[key]; got.treatment == statisticTreatmentUnmapped || got.metric != target.metric {
				t.Errorf("exactStatisticNames[%q] exports %s but classifyStatistic returns treatment %v, %s",
					key, statisticMetricName(target.metric), got.treatment, statisticMetricName(got.metric))
			}
		}
	})

	t.Run("every labelled exact name is pinned", func(t *testing.T) {
		// Arrange: without this, a new entry can be added with no expectation
		// and its label is then free to be wrong.
		entries := exactStatisticNames

		// Act
		var unpinned []string
		for key, target := range entries {
			if _, pinned := pinnedLabels[key]; len(target.fixedLabels) > 0 && !pinned {
				unpinned = append(unpinned, key)
			}
		}

		// Assert
		if len(unpinned) != 0 {
			t.Errorf("exactStatisticNames entries %v carry labels but nothing pins them", unpinned)
		}
	})

	t.Run("returned labels do not alias the tables", func(t *testing.T) {
		// Arrange: checking for corruption via append cannot fail: every
		// fixedLabels is a composite literal with len == cap, and append on
		// a full slice always reallocates. Compare the backing arrays
		// instead, which goes red the moment the clone is removed.
		const key = "pkt4-queue-full"
		target := exactStatisticNames[key]

		// Act
		labels := classifyStatistic(key).labels

		// Assert
		if len(labels) == 0 || len(target.fixedLabels) == 0 {
			t.Fatalf("expected %q to carry a label", key)
		}
		if &labels[0] == &target.fixedLabels[0] {
			t.Error("classifyStatistic returned the mapping table's own backing array")
		}
	})

	for suffix, want := range subnetSuffixes {
		t.Run("subnet suffix "+suffix, func(t *testing.T) {
			// Arrange: the subnet id is the first label, then the entry's
			// fixed labels, or none for a suffix not exported; an exact
			// check catches a stray one. The key is built as each zero's is
			// (statistics_unreported.go), so the two forms of a key agree.
			const subnetID = "7"
			key := subnetStatisticKey(subnetID, suffix)
			wantClassification := mappedAs(want.statisticMapping, subnetID)

			// Act
			got := classifyStatistic(key)

			// Assert
			assertStatisticClassification(t, key, got, wantClassification)
		})
	}

	for suffix, want := range poolSuffixes {
		t.Run("pool suffix "+suffix, func(t *testing.T) {
			// Arrange: the subnet id and the pool-id are the first labels,
			// then the entry's fixed labels, or none for a suffix not
			// exported.
			const subnetID, poolID = 7, 9
			key := keatest.PoolKey(subnetID, poolID, suffix)
			wantClassification := mappedAs(want, strconv.Itoa(subnetID), strconv.Itoa(poolID))

			// Act
			got := classifyStatistic(key)

			// Assert
			assertStatisticClassification(t, key, got, wantClassification)
		})
	}

	for suffix, want := range packetSuffixes {
		t.Run("packet suffix "+suffix, func(t *testing.T) {
			// Arrange: the operation is the only label these carry.
			const operation = "discover"
			key := "pkt4-" + operation + suffix

			// Act
			got := classifyStatistic(key)

			// Assert
			assertStatisticClassification(t, key, got, exportedAs(want, operation))
		})
	}
}
