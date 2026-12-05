package main

import (
	"maps"
	"regexp"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/scrape/scrapetest"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// The exporter's contract with whoever reads its metrics: the metric set it
// exports. The unit tests and the compatibility check in compat_test.go both
// hold the exporter to it.

// metricContract is every metric family the exporter exports, with its label
// names sorted: the exporter's public API.
var metricContract = map[string][]string{
	"kea_command_up":                               {"command"},
	"kea_dhcp4_addresses_assigned":                 {"subnet"},
	"kea_dhcp4_addresses_capacity":                 {"subnet"},
	"kea_dhcp4_addresses_declined":                 {"subnet"},
	"kea_dhcp4_allocation_failures_by_cause_total": {"cause"},
	"kea_dhcp4_allocation_failures_by_scope_total": {"scope"},
	"kea_dhcp4_assignments_by_subnet_total":        {"subnet"},
	"kea_dhcp4_assignments_total":                  {},
	"kea_dhcp4_config_load_time_seconds":           {},
	"kea_dhcp4_declined_reclaimed_by_subnet_total": {"subnet"},
	"kea_dhcp4_declined_reclaimed_total":           {},
	"kea_dhcp4_ha_communication_interrupted":       {"peer", "relationship"},
	"kea_dhcp4_ha_enabled":                         {},
	"kea_dhcp4_ha_local_state_info":                {"mode", "peer", "relationship", "role", "state"},
	"kea_dhcp4_ha_partner_in_touch":                {"peer", "relationship"},
	"kea_dhcp4_ha_partner_last_contact_seconds":    {"peer", "relationship"},
	"kea_dhcp4_ha_partner_state_info":              {"peer", "relationship", "role", "state"},
	"kea_dhcp4_lease_reuses_total":                 {"subnet"},
	"kea_dhcp4_leases_reclaimed_by_subnet_total":   {"subnet"},
	"kea_dhcp4_leases_reclaimed_total":             {},
	"kea_dhcp4_multi_threading_enabled":            {},
	"kea_dhcp4_packet_queue_capacity":              {},
	"kea_dhcp4_packet_queue_length_average":        {"window"},
	"kea_dhcp4_packets_dropped_by_reason_total":    {"reason"},
	"kea_dhcp4_packets_dropped_total":              {},
	"kea_dhcp4_packets_received_total":             {"type"},
	"kea_dhcp4_packets_sent_total":                 {"type"},
	"kea_dhcp4_reservation_conflicts_total":        {"subnet"},
	"kea_dhcp4_service_disabled_by":                {"reason"},
	"kea_dhcp4_service_enabled":                    {},
	"kea_dhcp4_sockets_errors":                     {},
	"kea_dhcp4_sockets_state":                      {"state"},
	"kea_dhcp4_start_time_seconds":                 {},
	"kea_dhcp4_thread_pool_size":                   {},
	"kea_exporter_build_info":                      {"goversion", "revision", "version"},
	"kea_exporter_unhandled_statistics":            {},
	"kea_exporter_unhandled_status_fields":         {},
	"kea_scrape_duration_seconds":                  {},
	"kea_scrape_errors_total":                      {"command"},
	"kea_up":                                       {},
}

// withoutRelationshipMetrics is contract without the families labelled by HA
// relationship, which a Kea with no HA hook does not report.
func withoutRelationshipMetrics(contract map[string][]string) map[string][]string {
	kept := maps.Clone(contract)
	maps.DeleteFunc(kept, func(_ string, labels []string) bool {
		return slices.Contains(labels, "relationship")
	})
	return kept
}

// assertExportsExactly fails the test unless families are exactly the
// families in want, each with exactly its label names.
func assertExportsExactly(t *testing.T, families []*dto.MetricFamily, want map[string][]string) {
	t.Helper()
	exported := map[string][]string{}
	for _, family := range families {
		labels := []string{}
		if len(family.GetMetric()) > 0 {
			for _, label := range family.GetMetric()[0].GetLabel() {
				labels = append(labels, label.GetName())
			}
		}
		slices.Sort(labels)
		exported[family.GetName()] = labels
	}
	for name, wantLabels := range want {
		got, ok := exported[name]
		if !ok {
			t.Errorf("%s was expected but not exported", name)
			continue
		}
		if !slices.Equal(got, wantLabels) {
			t.Errorf("%s exports labels %v, want %v", name, got, wantLabels)
		}
	}
	for name := range exported {
		if _, ok := want[name]; !ok {
			t.Errorf("%s is exported but not expected; a new metric belongs in metricContract and docs/reference/metrics.md", name)
		}
	}
}

func TestExportedMetricSetIsExactlyTheContract(t *testing.T) {
	// Metric names and label sets are this exporter's public API: renaming or
	// dropping one breaks dashboards and alerts downstream. The per-family
	// CollectAndCompare tests each name the families they check, so a metric
	// added or removed elsewhere fails none of them. This pins the whole set,
	// so a change to it has to be a deliberate edit here rather than a side
	// effect noticed after release.

	// Arrange
	collector := newCollector(healthyKea(t), scrapetest.Report(scrapetest.QuietLogger))

	// Act
	families := scrapetest.Gather(t, collector, buildInfoGauge(testBuild))

	// Assert
	assertExportsExactly(t, families, metricContract)
}

func TestKeaWithoutHAExportsTheContractWithoutRelationshipMetrics(t *testing.T) {
	// The compatibility check runs a Kea with no HA hook and expects exactly
	// the contract without the families labelled by HA relationship. Pinned
	// here against that Kea's captured status-get, so that expectation is
	// checked on every pull request, and a helper that dropped too many
	// families fails.

	// Arrange
	kea := healthyKea(t)
	kea.Replies["status-get"] = keatest.Arguments(t, keatest.StatusGetNoHA)
	collector := newCollector(kea, scrapetest.Report(scrapetest.QuietLogger))

	// Act
	families := scrapetest.Gather(t, collector, buildInfoGauge(testBuild))

	// Assert
	assertExportsExactly(t, families, withoutRelationshipMetrics(metricContract))
}

func TestDescribeSendsEveryFamilyOfTheContractOnce(t *testing.T) {
	// A family is described by the part or the collector that exports it, so
	// one left out would be emitted but never described, and one described by
	// two would fail registration. The pedantic registry that Gather uses
	// rejects a family emitted without being described; this pins the other
	// direction, against the contract rather than against each part.

	// Arrange
	sources := []prometheus.Collector{newCollector(nil, scrapetest.Report(scrapetest.QuietLogger)), buildInfoGauge(testBuild)}
	fqName := regexp.MustCompile(`fqName: "([^"]+)"`)

	// Act
	sent := make(chan *prometheus.Desc)
	go func() {
		for _, source := range sources {
			source.Describe(sent)
		}
		close(sent)
	}()
	described := map[string]int{}
	for desc := range sent {
		match := fqName.FindStringSubmatch(desc.String())
		if match == nil {
			t.Fatalf("no fqName in descriptor %s", desc)
		}
		described[match[1]]++
	}

	// Assert
	for name := range metricContract {
		if count := described[name]; count != 1 {
			t.Errorf("%s is described %d times, want once", name, count)
		}
	}
	for name := range described {
		if _, ok := metricContract[name]; !ok {
			t.Errorf("%s is described but not in metricContract", name)
		}
	}
}
