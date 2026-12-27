package main

import (
	"maps"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	dto "github.com/prometheus/client_model/go"
)

// The exporter's contract with whoever reads its metrics: the metric set it
// exports. The unit tests and the compatibility check in compat_test.go both
// hold the exporter to it.

// promhttpErrors is the family promhttp adds to every /metrics response, the
// handler's count of failed scrapes; it belongs to client_golang, not to the
// exporter's contract.
const promhttpErrors = "promhttp_metric_handler_errors_total"

// exportedFamilies runs the exporter with args against controlSocket,
// scrapes /metrics once, and returns every family the scrape held but those
// known not to be the exporter's own: the fake process's runtime collectors
// and promhttpErrors. Any other family, whatever its name, is the
// exporter's.
func exportedFamilies(t *testing.T, controlSocket keatest.ControlSocket, args ...string) []*dto.MetricFamily {
	t.Helper()
	fake := newFakeProcess(nil, nil)
	fake.proc.keaTransport = controlSocket
	notOwn := append(promtest.DescribedNames(t, fake.proc.runtimeCollectors...), promhttpErrors)
	exited := startRun(t, fake, "kea-prom-exporter", args...)
	body := scrapeMetrics(t, fake.listener.dial(t))
	fake.deliverSignal()
	receive(t, exited, "run to exit")
	var families []*dto.MetricFamily
	for name, family := range exposed(t, body) {
		if !slices.Contains(notOwn, name) {
			families = append(families, family)
		}
	}
	return families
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
	"kea_command_up":                                          gauge("command"),
	"kea_dhcp4_addresses_assigned":                            gauge("subnet"),
	"kea_dhcp4_addresses_assigned_by_pool":                    gauge("pool", "subnet"),
	"kea_dhcp4_addresses_capacity":                            gauge("subnet"),
	"kea_dhcp4_addresses_capacity_by_pool":                    gauge("pool", "subnet"),
	"kea_dhcp4_addresses_declined":                            gauge("subnet"),
	"kea_dhcp4_addresses_declined_by_pool":                    gauge("pool", "subnet"),
	"kea_dhcp4_allocation_failures_by_cause_total":            counter("cause"),
	"kea_dhcp4_allocation_failures_by_scope_total":            counter("scope"),
	"kea_dhcp4_allocation_failures_by_subnet_and_cause_total": counter("cause", "subnet"),
	"kea_dhcp4_allocation_failures_by_subnet_and_scope_total": counter("scope", "subnet"),
	"kea_dhcp4_assignments_by_pool_total":                     counter("pool", "subnet"),
	"kea_dhcp4_assignments_by_subnet_total":                   counter("subnet"),
	"kea_dhcp4_assignments_total":                             counter(),
	"kea_dhcp4_config_load_time_seconds":                      gauge(),
	"kea_dhcp4_declined_reclaimed_by_pool_total":              counter("pool", "subnet"),
	"kea_dhcp4_declined_reclaimed_by_subnet_total":            counter("subnet"),
	"kea_dhcp4_declined_reclaimed_total":                      counter(),
	"kea_dhcp4_ha_communication_interrupted":                  gauge("peer", "relationship"),
	"kea_dhcp4_ha_enabled":                                    gauge(),
	"kea_dhcp4_ha_local_state":                                gauge("peer", "relationship", "state"),
	"kea_dhcp4_ha_partner_analyzed_packets":                   gauge("peer", "relationship"),
	"kea_dhcp4_ha_partner_clock_skew_seconds":                 gauge("peer", "relationship"),
	"kea_dhcp4_ha_partner_connecting_clients":                 gauge("peer", "relationship"),
	"kea_dhcp4_ha_partner_in_touch":                           gauge("peer", "relationship"),
	"kea_dhcp4_ha_partner_last_contact_seconds":               gauge("peer", "relationship"),
	"kea_dhcp4_ha_partner_state":                              gauge("peer", "relationship", "state"),
	"kea_dhcp4_ha_partner_unacked_clients":                    gauge("peer", "relationship"),
	"kea_dhcp4_ha_partner_unacked_clients_left":               gauge("peer", "relationship"),
	"kea_dhcp4_ha_relationship_info":                          gauge("mode", "partner_role", "peer", "relationship", "role"),
	"kea_dhcp4_ha_scope_served":                               gauge("peer", "relationship", "scope", "server"),
	"kea_dhcp4_lease_reuses_total":                            counter("subnet"),
	"kea_dhcp4_leases_reclaimed_by_pool_total":                counter("pool", "subnet"),
	"kea_dhcp4_leases_reclaimed_by_subnet_total":              counter("subnet"),
	"kea_dhcp4_leases_reclaimed_total":                        counter(),
	"kea_dhcp4_multi_threading_enabled":                       gauge(),
	"kea_dhcp4_packet_queue_capacity":                         gauge(),
	"kea_dhcp4_packet_queue_length_average":                   gauge("window"),
	"kea_dhcp4_packets_dropped_by_reason_total":               counter("reason"),
	"kea_dhcp4_packets_dropped_total":                         counter(),
	"kea_dhcp4_packets_received_total":                        counter("type"),
	"kea_dhcp4_packets_sent_total":                            counter("type"),
	"kea_dhcp4_reservation_conflicts_total":                   counter("subnet"),
	"kea_dhcp4_service_disabled_by":                           gauge("reason"),
	"kea_dhcp4_service_enabled":                               gauge(),
	"kea_dhcp4_sockets_errors":                                gauge(),
	"kea_dhcp4_sockets_state":                                 gauge("state"),
	"kea_dhcp4_start_time_seconds":                            gauge(),
	"kea_dhcp4_subnet_info":                                   gauge("prefix", "shared_network", "subnet"),
	"kea_dhcp4_thread_pool_size":                              gauge(),
	"kea_exporter_build_info":                                 gauge("goversion", "revision", "version"),
	"kea_dhcp4_lease_expiry_time_seconds":                     gauge("client_id", "hostname", "ip", "mac", "subnet"),
	"kea_exporter_lease_table_read_time_seconds":              gauge(),
	"kea_exporter_subnet_info_read_time_seconds":              gauge(),
	"kea_exporter_unhandled_statistics":                       gauge(),
	"kea_exporter_unhandled_status_fields":                    gauge(),
	"kea_scrape_duration_seconds":                             gauge(),
	"kea_scrape_errors_total":                                 counter("command"),
	"kea_up":                                                  gauge(),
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
	// of them. This pins the whole set, with every optional export on, so a
	// change to it has to be a deliberate edit here rather than a side
	// effect noticed after release.

	// Arrange
	controlSocket := exportsControlSocket(t)

	// Act
	families := exportedFamilies(t, controlSocket, leaseExportOn, subnetExportOn, poolStatisticsOn)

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
	controlSocket := exportsControlSocket(t)
	controlSocket.Replies["status-get"] = keatest.Reply(t, keatest.StatusGetNoHA)

	// Act
	families := exportedFamilies(t, controlSocket, leaseExportOn, subnetExportOn, poolStatisticsOn)

	// Assert
	assertExportsExactly(t, families, withoutRelationshipMetrics(metricContract))
}

func TestAnOptionalExportOffExportsTheContractWithoutItsFamilies(t *testing.T) {
	// The lease, subnet and per-pool exports are each off unless asked for,
	// and an export off leaves out exactly its own families, whatever Kea
	// would answer: a family of an export not asked for would cost Kea
	// commands or series nobody wanted, and the subnet export's config-get
	// fallback returns Kea's secrets.
	tests := []struct {
		name    string
		args    []string
		missing []string
	}{
		{"all off", nil, slices.Concat(leaseFamilies, subnetFamilies, poolFamilies)},
		{"the lease export off", []string{subnetExportOn, poolStatisticsOn}, leaseFamilies},
		{"the subnet export off", []string{leaseExportOn, poolStatisticsOn}, subnetFamilies},
		{"the per-pool export off", []string{leaseExportOn, subnetExportOn}, poolFamilies},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			controlSocket := exportsControlSocket(t)

			// Act
			families := exportedFamilies(t, controlSocket, testCase.args...)

			// Assert
			assertExportsExactly(t, families, withoutFamilies(metricContract, testCase.missing))
		})
	}
}

// The arguments that turn an optional export on.
const (
	leaseExportOn    = "--lease-export=all"
	subnetExportOn   = "--subnet-info"
	poolStatisticsOn = "--pool-statistics"
)

// exportsControlSocket returns a healthy control socket that also answers
// the commands of the optional exports with Kea 3.2.1's captures:
// lease4-get-page with the page of the compatibility check's leases,
// shorter than a page, so the whole table, and list-commands and
// subnet4-list as a Kea with the subnet_cmds hook answers them.
func exportsControlSocket(t *testing.T) keatest.ControlSocket {
	t.Helper()
	controlSocket := keatest.HealthyControlSocket(t)
	controlSocket.Replies["lease4-get-page"] = keatest.Reply(t, keatest.Lease4GetPage321)
	controlSocket.Replies["list-commands"] = keatest.Reply(t, keatest.ListCommands321)
	controlSocket.Replies["subnet4-list"] = keatest.Reply(t, keatest.Subnet4List321)
	return controlSocket
}

// leaseFamilies are the families of the lease export.
var leaseFamilies = []string{"kea_dhcp4_lease_expiry_time_seconds", "kea_exporter_lease_table_read_time_seconds"}

// subnetFamilies are the families of the subnet export.
var subnetFamilies = []string{"kea_dhcp4_subnet_info", "kea_exporter_subnet_info_read_time_seconds"}

// poolFamilies are the families of the per-pool export.
var poolFamilies = []string{
	"kea_dhcp4_addresses_assigned_by_pool", "kea_dhcp4_addresses_capacity_by_pool", "kea_dhcp4_addresses_declined_by_pool",
	"kea_dhcp4_assignments_by_pool_total", "kea_dhcp4_declined_reclaimed_by_pool_total", "kea_dhcp4_leases_reclaimed_by_pool_total",
}

// withoutFamilies is contract without the families named.
func withoutFamilies(contract map[string]family, names []string) map[string]family {
	kept := maps.Clone(contract)
	for _, name := range names {
		delete(kept, name)
	}
	return kept
}
