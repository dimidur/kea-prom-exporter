package stats

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// Tests for mapping.go: which statistic is exported as which metric.

func TestEveryShapeOfStatisticKeyIsClassified(t *testing.T) {
	// classify is a pure function of the key, so the mapping can be pinned
	// exhaustively without a scrape or a fake Kea, which a branch chain inside
	// a scraper cannot be.
	cases := []struct {
		name string
		key  string
		want classification
	}{
		{"subnet assigned", "subnet[1].assigned-addresses", exportedAs(metricAddressesAssigned, "1")},
		{"subnet capacity", "subnet[1].total-addresses", exportedAs(metricAddressesCapacity, "1")},
		{"multi-digit subnet id", "subnet[42].assigned-addresses", exportedAs(metricAddressesAssigned, "42")},

		// docs/explanation/metrics.md, "Totals of other series are not
		// exported".
		{"per-pool is not exported", "subnet[1].pool[0].assigned-addresses", notExportedStatistic},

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
		{"unknown pkt4 shape", "pkt4-some-future-counter", unmappedStatistic},
		{"empty key", "", unmappedStatistic},

		// Malformed shapes must be reported, not skipped: they mean Kea
		// emitted something this parser does not understand.
		{"subnet with no closing bracket", "subnet[1.assigned-addresses", unmappedStatistic},
		{"subnet truncated after bracket", "subnet[1]", unmappedStatistic},
		{"subnet with no dot after the bracket", "subnet[1]_assigned-addresses", unmappedStatistic},
		{"pool-like key with no dot after the bracket", "subnet[1]_pool[0].assigned-addresses", unmappedStatistic},
		{"subnet id containing a bracket", "subnet[1]].assigned-addresses", unmappedStatistic},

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
		{"per-subnet alloc fail duplicates the global", "subnet[1].v4-allocation-fail", notExportedStatistic},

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
			got := classify(key)

			// Assert
			assertClassification(t, key, got, testCase.want)
		})
	}
}

// exportedAs is the classification of a statistic exported as metric with
// labels.
func exportedAs(metric *metric, labels ...string) classification {
	return classification{treatment: treatmentExported, metric: metric, labels: labels}
}

// assertClassification fails the test unless got is want: the same
// treatment, the same metric by identity, and the same labels.
func assertClassification(t *testing.T, key string, got, want classification) {
	t.Helper()
	if got.treatment != want.treatment || got.metric != want.metric {
		t.Errorf("classify(%q) = treatment %v, metric %s; want treatment %v, metric %s",
			key, got.treatment, nameOf(got.metric), want.treatment, nameOf(want.metric))
	}
	if !reflect.DeepEqual(got.labels, want.labels) {
		t.Errorf("classify(%q) labels = %#v, want %#v", key, got.labels, want.labels)
	}
}

// nameOf is metric's name for a failure message, or says there is none.
func nameOf(metric *metric) string {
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
	// exactNames, which would make the assertion a restatement of the code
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
			labelsFor[key] = classify(key).labels
		}

		// Assert
		for key, want := range pinnedLabels {
			if !reflect.DeepEqual(labelsFor[key], want) {
				t.Errorf("classify(%q) labels = %#v, want %#v", key, labelsFor[key], want)
			}
		}
	})

	t.Run("every exact name is reachable", func(t *testing.T) {
		// Arrange
		keys := slices.Collect(maps.Keys(exactNames))

		// Act
		classified := map[string]classification{}
		for _, key := range keys {
			classified[key] = classify(key)
		}

		// Assert
		for key, target := range exactNames {
			if got := classified[key]; got.treatment == treatmentUnmapped || got.metric != target.metric {
				t.Errorf("exactNames[%q] exports %s but classify returns treatment %v, %s",
					key, nameOf(target.metric), got.treatment, nameOf(got.metric))
			}
		}
	})

	t.Run("every labelled exact name is pinned", func(t *testing.T) {
		// Arrange: without this, a new entry can be added with no expectation
		// and its label is then free to be wrong.
		entries := exactNames

		// Act
		var unpinned []string
		for key, target := range entries {
			if _, pinned := pinnedLabels[key]; len(target.fixedLabels) > 0 && !pinned {
				unpinned = append(unpinned, key)
			}
		}

		// Assert
		if len(unpinned) != 0 {
			t.Errorf("exactNames entries %v carry labels but nothing pins them", unpinned)
		}
	})

	t.Run("returned labels do not alias the tables", func(t *testing.T) {
		// Arrange: checking for corruption via append cannot fail: every
		// fixedLabels is a composite literal with len == cap, and append on
		// a full slice always reallocates. Compare the backing arrays
		// instead, which goes red the moment the clone is removed.
		const key = "pkt4-queue-full"
		target := exactNames[key]

		// Act
		labels := classify(key).labels

		// Assert
		if len(labels) == 0 || len(target.fixedLabels) == 0 {
			t.Fatalf("expected %q to carry a label", key)
		}
		if &labels[0] == &target.fixedLabels[0] {
			t.Error("classify returned the package table's own backing array")
		}
	})

	for suffix, want := range subnetSuffixes {
		t.Run("subnet suffix "+suffix, func(t *testing.T) {
			// Arrange: exactly one label, the subnet id, or none for an
			// entry not exported. These entries carry no fixed labels, so a
			// looser check would let a stray label through.
			const subnetID = "7"
			key := "subnet[" + subnetID + "]." + suffix
			wantClassification := exportedAs(want.metric, subnetID)
			if want.metric == nil {
				wantClassification = notExportedStatistic
			}

			// Act
			got := classify(key)

			// Assert
			assertClassification(t, key, got, wantClassification)
		})
	}

	for suffix, want := range packetSuffixes {
		t.Run("packet suffix "+suffix, func(t *testing.T) {
			// Arrange: the operation is the only label these carry.
			const operation = "discover"
			key := "pkt4-" + operation + suffix

			// Act
			got := classify(key)

			// Assert
			assertClassification(t, key, got, exportedAs(want.metric, operation))
		})
	}
}

func TestTheLabelsOfEveryEntryFitItsMetric(t *testing.T) {
	// MustNewConstMetric panics when the label count disagrees with the
	// metric, which fails every scrape that reaches the statistic rather
	// than producing one bad metric. Every entry of every table is checked,
	// so a statistic absent from the captures is covered too.

	// Arrange: a key for every entry, as Kea would report it.
	keys := slices.Collect(maps.Keys(exactNames))
	for suffix := range subnetSuffixes {
		keys = append(keys, "subnet[1]."+suffix)
	}
	for suffix := range packetSuffixes {
		keys = append(keys, "pkt4-discover"+suffix)
	}

	for _, key := range keys {
		t.Run(key, func(t *testing.T) {
			// Act
			got := classify(key)

			// Assert
			if got.treatment != treatmentExported {
				return
			}
			// Ask client_golang directly rather than parsing Desc.String():
			// NewConstMetric returns exactly the error MustNewConstMetric
			// panics on, so this is the real failure mode rather than a
			// rendering of it.
			if _, err := prometheus.NewConstMetric(got.metric.desc, got.metric.typ, 0, got.labels...); err != nil {
				t.Errorf("%q yields labels %#v that its metric rejects: %v", key, got.labels, err)
			}
		})
	}
}

func TestTablesWithoutFixedLabelSupportDoNotUseIt(t *testing.T) {
	// This guards the tables, not one entry: classifySubnet and
	// classifyPacket deliberately ignore fixedLabels, so an entry that sets
	// them would have its label silently dropped.

	// Arrange
	tables := map[string]map[string]mapping{
		"subnetSuffixes": subnetSuffixes,
		"packetSuffixes": packetSuffixes,
	}

	// Act + Assert
	for name, table := range tables {
		for key, target := range table {
			if len(target.fixedLabels) != 0 {
				t.Errorf("%s[%q] sets fixedLabels=%#v, but its classifier does not consult them, so the label would be dropped silently. Add the handling with the entry that needs it.",
					name, key, target.fixedLabels)
			}
		}
	}
}

func TestExportedMetricsAreEachMetricOnceInOrderOfName(t *testing.T) {
	// The scraper describes these, so the order is stable from run to run, and
	// a metric two entries share is described once.

	// Arrange: a metric only entries with fixed labels export, two of them.
	shared := metricAllocFailByCause

	// Act
	metrics := exportedMetrics()

	// Assert
	var names []string
	for _, exported := range metrics {
		names = append(names, exported.name)
	}
	if !slices.IsSorted(names) || len(slices.Compact(slices.Clone(names))) != len(names) {
		t.Errorf("exportedMetrics = %v, want each name once, sorted", names)
	}
	if !slices.Contains(metrics, shared) {
		t.Errorf("exportedMetrics leaves out %s, which only entries with fixed labels export", shared.name)
	}
}
