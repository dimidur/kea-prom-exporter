// Package stats is the statistic-get-all part of a scrape: which Kea
// statistic is exported as which metric, and what each statistic in a reply
// becomes.
package stats

// What each statistic is exported as: the metric family, its help text,
// labels, and the type of its value; and the count of statistics the part
// cannot read.
//
// One reason to change: what the exporter calls a statistic's metric, or
// how it describes it. Which Kea statistic feeds which metric is mapping.go.

import (
	"github.com/dimidur/kea-prom-exporter/internal/kea"
	"github.com/dimidur/kea-prom-exporter/internal/scrape"
	"github.com/prometheus/client_golang/prometheus"
)

// metric is a metric family a statistic is exported as, and the type of its
// value. Each is defined once below and referenced by the table rows in
// mapping.go, so a row cannot name a metric that does not exist.
type metric struct {
	name string
	desc *prometheus.Desc
	typ  prometheus.ValueType
}

// gaugeMetric is a gauge in the service namespace.
func gaugeMetric(name, help string, labels ...string) *metric {
	return newMetric(name, help, prometheus.GaugeValue, labels)
}

// counterMetric is a counter in the service namespace.
func counterMetric(name, help string, labels ...string) *metric {
	return newMetric(name, help, prometheus.CounterValue, labels)
}

// newMetric is the metric called name in the service namespace.
func newMetric(name, help string, typ prometheus.ValueType, labels []string) *metric {
	fullName := kea.ServiceNamespace + name
	return &metric{name: fullName, desc: prometheus.NewDesc(fullName, help, labels, nil), typ: typ}
}

// A statistic exported both server-wide and by subnet has two metrics, named
// apart so the two are never summed together (docs/explanation/metrics.md,
// "Counters Kea resets on reconfiguration").
var (
	metricAddressesAssigned = gaugeMetric("_addresses_assigned",
		"Currently assigned IPv4 addresses in the subnet, for configured subnets only. Includes declined addresses: Kea keeps them assigned so pool-utilisation stays meaningful, so do not add "+kea.ServiceNamespace+"_addresses_declined to this.",
		"subnet")
	metricAddressesCapacity = gaugeMetric("_addresses_capacity",
		"Pool size: total IPv4 addresses in the subnet's pools.", "subnet")
	metricAddressesDeclined = gaugeMetric("_addresses_declined",
		"Addresses currently declined, and so withdrawn from use.", "subnet")

	metricPacketsReceived = counterMetric("_packets_received_total", "Total DHCPv4 packets received by type.", "type")
	metricPacketsSent     = counterMetric("_packets_sent_total", "Total DHCPv4 packets sent by type.", "type")
	metricPacketsDropped  = counterMetric("_packets_dropped_total",
		"Total inbound DHCPv4 packets dropped. Equal to the sum of "+kea.ServiceNamespace+"_packets_dropped_by_reason_total, and stays correct when a Kea release adds a reason this exporter does not know.")
	metricDropReason = counterMetric("_packets_dropped_by_reason_total",
		"Inbound DHCPv4 packets dropped, by reason. These sum to "+kea.ServiceNamespace+"_packets_dropped_total, so use one or the other; adding them together double-counts.",
		"reason")

	metricAllocFailByScope = counterMetric("_allocation_failures_by_scope_total",
		"Server-wide address allocation failures by where the client was looked up. A true partition: shared-network and subnet sum to the total.",
		"scope")
	metricAllocFailByCause = counterMetric("_allocation_failures_by_cause_total",
		"Server-wide address allocation failures by cause. A second true partition of the SAME failures: no-pools and attempts-exhausted also sum to the total, so do not add this to "+kea.ServiceNamespace+"_allocation_failures_by_scope_total.",
		"cause")

	metricAssignments = counterMetric("_assignments_total",
		"Addresses assigned to clients since Kea started or the statistic was reset, server-wide: new leases and expired leases taken up again, not renewals. Kept across a configuration change.")
	metricAssignmentsBySubnet = counterMetric("_assignments_by_subnet_total",
		"The same assignments, by subnet: never add them to "+kea.ServiceNamespace+"_assignments_total. Kea resets these to 0 on every configuration change.",
		"subnet")
	metricLeasesReclaimed = counterMetric("_leases_reclaimed_total",
		"Expired leases Kea has reclaimed since it started or the statistic was reset, server-wide. Kept across a configuration change.")
	metricLeasesReclaimedBySubnet = counterMetric("_leases_reclaimed_by_subnet_total",
		"The same reclaimed leases, by subnet: never add them to "+kea.ServiceNamespace+"_leases_reclaimed_total. Kea resets these to 0 on every configuration change.",
		"subnet")
	metricDeclinedReclaimed = counterMetric("_declined_reclaimed_total",
		"Declined addresses Kea has returned to the pool after their probation since it started or the statistic was reset, server-wide. Each is also counted in "+kea.ServiceNamespace+"_leases_reclaimed_total, so never add the two. Kept across a configuration change.")
	metricDeclinedReclaimedBySubnet = counterMetric("_declined_reclaimed_by_subnet_total",
		"The same returned addresses, by subnet: never add them to "+kea.ServiceNamespace+"_declined_reclaimed_total. Kea resets these to 0 on every configuration change.",
		"subnet")
	metricLeaseReuses = counterMetric("_lease_reuses_total",
		"Requests and offers Kea answered from the client's existing lease without writing it to the lease database (lease caching), by subnet.",
		"subnet")
	metricReservationConflicts = counterMetric("_reservation_conflicts_total",
		"Times a client's reserved address was held by another client's lease, by the subnet of that lease.",
		"subnet")
)

// unhandledStatistics counts the distinct statistics the part cannot read.
var unhandledStatistics = prometheus.NewDesc(scrape.ExporterNamespace+"_unhandled_statistics",
	"Number of distinct Kea statistics seen that this exporter has no mapping for, or whose value is not a number.", nil, nil)
