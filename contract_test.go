package main

import (
	"log/slog"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// The exporter's contract with whoever reads its metrics: the metric set it
// exports, and the collector of Kea's metrics it is checked against. The
// unit tests and the compatibility check in compat_test.go both hold the
// exporter to it.

// keaCollector returns a collector that scrapes caller with the scrapers
// collect.NewScrapers builds, logging to log and reading the time from now.
func keaCollector(caller collect.Caller, log *slog.Logger, now func() time.Time) *collect.Collector {
	return collect.NewCollector(caller, collect.NewScrapers(now), log, now)
}

// family is what the contract fixes of a metric family: its type, and its
// label names, sorted.
type family struct {
	kind   dto.MetricType
	labels []string
}

// gauge is a gauge family with labels.
func gauge(labels ...string) family { return family{dto.MetricType_GAUGE, labels} }

// counter is a counter family with labels.
func counter(labels ...string) family { return family{dto.MetricType_COUNTER, labels} }

// metricContract is every metric family the exporter exports, with its type
// and label names: the exporter's public API.
var metricContract = map[string]family{
	"kea_command_up":                               gauge("command"),
	"kea_dhcp4_addresses_assigned":                 gauge("subnet"),
	"kea_dhcp4_addresses_capacity":                 gauge("subnet"),
	"kea_dhcp4_addresses_declined":                 gauge("subnet"),
	"kea_dhcp4_allocation_failures_by_cause_total": counter("cause"),
	"kea_dhcp4_allocation_failures_by_scope_total": counter("scope"),
	"kea_dhcp4_assignments_by_subnet_total":        counter("subnet"),
	"kea_dhcp4_assignments_total":                  counter(),
	"kea_dhcp4_config_load_time_seconds":           gauge(),
	"kea_dhcp4_declined_reclaimed_by_subnet_total": counter("subnet"),
	"kea_dhcp4_declined_reclaimed_total":           counter(),
	"kea_dhcp4_ha_communication_interrupted":       gauge("peer", "relationship"),
	"kea_dhcp4_ha_enabled":                         gauge(),
	"kea_dhcp4_ha_local_state":                     gauge("peer", "relationship", "state"),
	"kea_dhcp4_ha_partner_analyzed_packets":        gauge("peer", "relationship"),
	"kea_dhcp4_ha_partner_clock_skew_seconds":      gauge("peer", "relationship"),
	"kea_dhcp4_ha_partner_connecting_clients":      gauge("peer", "relationship"),
	"kea_dhcp4_ha_partner_in_touch":                gauge("peer", "relationship"),
	"kea_dhcp4_ha_partner_last_contact_seconds":    gauge("peer", "relationship"),
	"kea_dhcp4_ha_partner_state":                   gauge("peer", "relationship", "state"),
	"kea_dhcp4_ha_partner_unacked_clients":         gauge("peer", "relationship"),
	"kea_dhcp4_ha_partner_unacked_clients_left":    gauge("peer", "relationship"),
	"kea_dhcp4_ha_relationship_info":               gauge("mode", "partner_role", "peer", "relationship", "role"),
	"kea_dhcp4_ha_scope_served":                    gauge("peer", "relationship", "scope", "server"),
	"kea_dhcp4_lease_reuses_total":                 counter("subnet"),
	"kea_dhcp4_leases_reclaimed_by_subnet_total":   counter("subnet"),
	"kea_dhcp4_leases_reclaimed_total":             counter(),
	"kea_dhcp4_multi_threading_enabled":            gauge(),
	"kea_dhcp4_packet_queue_capacity":              gauge(),
	"kea_dhcp4_packet_queue_length_average":        gauge("window"),
	"kea_dhcp4_packets_dropped_by_reason_total":    counter("reason"),
	"kea_dhcp4_packets_dropped_total":              counter(),
	"kea_dhcp4_packets_received_total":             counter("type"),
	"kea_dhcp4_packets_sent_total":                 counter("type"),
	"kea_dhcp4_reservation_conflicts_total":        counter("subnet"),
	"kea_dhcp4_service_disabled_by":                gauge("reason"),
	"kea_dhcp4_service_enabled":                    gauge(),
	"kea_dhcp4_sockets_errors":                     gauge(),
	"kea_dhcp4_sockets_state":                      gauge("state"),
	"kea_dhcp4_start_time_seconds":                 gauge(),
	"kea_dhcp4_thread_pool_size":                   gauge(),
	"kea_exporter_build_info":                      gauge("goversion", "revision", "version"),
	"kea_exporter_unhandled_statistics":            gauge(),
	"kea_exporter_unhandled_status_fields":         gauge(),
	"kea_scrape_duration_seconds":                  gauge(),
	"kea_scrape_errors_total":                      counter("command"),
	"kea_up":                                       gauge(),
}

// withoutRelationshipMetrics is contract without the families labelled by HA
// relationship, which a Kea with no HA hook does not report.
func withoutRelationshipMetrics(contract map[string]family) map[string]family {
	kept := maps.Clone(contract)
	maps.DeleteFunc(kept, func(_ string, wanted family) bool {
		return slices.Contains(wanted.labels, "relationship")
	})
	return kept
}

// assertExportsExactly fails the test unless families are exactly the
// families in want, each of its type and with exactly its label names.
func assertExportsExactly(t *testing.T, families []*dto.MetricFamily, want map[string]family) {
	t.Helper()
	exported := map[string]family{}
	for _, gathered := range families {
		labels := []string{}
		if len(gathered.GetMetric()) > 0 {
			for _, label := range gathered.GetMetric()[0].GetLabel() {
				labels = append(labels, label.GetName())
			}
		}
		slices.Sort(labels)
		exported[gathered.GetName()] = family{gathered.GetType(), labels}
	}
	for name, wanted := range want {
		got, ok := exported[name]
		if !ok {
			t.Errorf("%s was expected but not exported", name)
			continue
		}
		if got.kind != wanted.kind {
			t.Errorf("%s is a %s, want a %s", name, got.kind, wanted.kind)
		}
		if !slices.Equal(got.labels, wanted.labels) {
			t.Errorf("%s exports labels %v, want %v", name, got.labels, wanted.labels)
		}
	}
	for name := range exported {
		if _, ok := want[name]; !ok {
			t.Errorf("%s is exported but not expected; a new metric belongs in metricContract and docs/reference/metrics.md", name)
		}
	}
}

func TestExportedMetricSetIsExactlyTheContract(t *testing.T) {
	// Metric names, types and label sets are this exporter's public API:
	// renaming or dropping one, or turning a counter into a gauge, breaks
	// dashboards and alerts downstream. The per-family tests each name the
	// families they check, so a metric added or removed elsewhere fails none
	// of them. This pins the whole set, so a change to it has to be a
	// deliberate edit here rather than a side effect noticed after release.

	// Arrange
	collector := keaCollector(collecttest.HealthyKea(t), logtest.QuietLogger, clocktest.Stopped)

	// Act
	families := promtest.Gather(t, collector, buildInfoGauge(testBuild))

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
	kea := collecttest.HealthyKea(t)
	kea.Replies["status-get"] = keatest.Arguments(t, keatest.StatusGetNoHA)
	collector := keaCollector(kea, logtest.QuietLogger, clocktest.Stopped)

	// Act
	families := promtest.Gather(t, collector, buildInfoGauge(testBuild))

	// Assert
	assertExportsExactly(t, families, withoutRelationshipMetrics(metricContract))
}

func TestDescribeSendsEveryFamilyOfTheContractOnce(t *testing.T) {
	// A family is described by the scraper or collector that exports it, so
	// one left out would be emitted but never described, and one described by
	// two would fail registration. The pedantic registry that
	// promtest.Gather uses rejects a family emitted without being described;
	// this pins the other direction, against the contract rather than against
	// each scraper.

	// Arrange
	sources := []prometheus.Collector{keaCollector(nil, logtest.QuietLogger, clocktest.Stopped), buildInfoGauge(testBuild)}

	// Act
	names := promtest.DescribedNames(t, sources...)

	// Assert
	described := map[string]int{}
	for _, name := range names {
		described[name]++
	}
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
