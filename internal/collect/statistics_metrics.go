package collect

// What each statistic of statistic-get-all is exported as: the metric
// family, its help text, labels, and the type of its value.
//
// One reason to change: what the exporter calls a statistic's metric, or
// how it describes it. Which Kea statistic feeds which metric is
// statistics_mapping.go.

import "github.com/prometheus/client_golang/prometheus"

// statisticMetric is a metric family a statistic is exported as, and the
// type of its value. Each is defined once below.
type statisticMetric struct {
	name string
	desc *prometheus.Desc
	typ  prometheus.ValueType
}

// gaugeStatisticMetric is a gauge prefixed with dhcp4Namespace.
func gaugeStatisticMetric(name, help string, labels ...string) *statisticMetric {
	return newStatisticMetric(name, help, prometheus.GaugeValue, labels)
}

// counterStatisticMetric is a counter prefixed with dhcp4Namespace.
func counterStatisticMetric(name, help string, labels ...string) *statisticMetric {
	return newStatisticMetric(name, help, prometheus.CounterValue, labels)
}

// newStatisticMetric is the metric called name, prefixed with
// dhcp4Namespace.
func newStatisticMetric(name, help string, typ prometheus.ValueType, labels []string) *statisticMetric {
	fullName := dhcp4Namespace + name
	return &statisticMetric{name: fullName, desc: prometheus.NewDesc(fullName, help, labels, nil), typ: typ}
}

// sharedNetworkFailureHelp ends the help of each per-subnet allocation
// failure metric: which subnet a failure in a shared network counts
// against.
const sharedNetworkFailureHelp = "A failure in a shared network counts against one of its subnets, " +
	"which can change from one failure to the next, so sum them over the network."

// A statistic exported both server-wide and by subnet has two metrics, named
// apart so the two are never summed together (docs/explanation/metrics.md,
// "Counters Kea resets on reconfiguration").
var (
	metricAddressesAssigned = gaugeStatisticMetric("_addresses_assigned",
		"Currently assigned IPv4 addresses in the subnet, for configured subnets only. Includes declined addresses: Kea keeps them assigned so pool-utilisation stays meaningful, so do not add "+dhcp4Namespace+"_addresses_declined to this.",
		"subnet")
	metricAddressesCapacity = gaugeStatisticMetric("_addresses_capacity",
		"Pool size: total IPv4 addresses in the subnet's pools.", "subnet")
	metricAddressesDeclined = gaugeStatisticMetric("_addresses_declined",
		"Addresses currently declined, and so withdrawn from use.", "subnet")

	metricPacketsReceived = counterStatisticMetric("_packets_received_total", "Total DHCPv4 packets received by type.", "type")
	metricPacketsSent     = counterStatisticMetric("_packets_sent_total", "Total DHCPv4 packets sent by type.", "type")
	metricPacketsDropped  = counterStatisticMetric("_packets_dropped_total",
		"Total inbound DHCPv4 packets dropped. Equal to the sum of "+dhcp4Namespace+"_packets_dropped_by_reason_total, and stays correct when a Kea release adds a reason this exporter does not know.")
	metricDropReason = counterStatisticMetric("_packets_dropped_by_reason_total",
		"Inbound DHCPv4 packets dropped, by reason. These sum to "+dhcp4Namespace+"_packets_dropped_total, so use one or the other; adding them together double-counts.",
		"reason")

	metricAllocFailByScope = counterStatisticMetric("_allocation_failures_by_scope_total",
		"Server-wide address allocation failures by where the client was looked up. A true partition: shared-network and subnet sum to the total.",
		"scope")
	metricAllocFailByCause = counterStatisticMetric("_allocation_failures_by_cause_total",
		"Server-wide address allocation failures by cause. A second true partition of the SAME failures: no-pools and attempts-exhausted also sum to the total, so do not add this to "+dhcp4Namespace+"_allocation_failures_by_scope_total.",
		"cause")
	metricAllocFailBySubnetAndScope = counterStatisticMetric("_allocation_failures_by_subnet_and_scope_total",
		"The same address allocation failures as "+dhcp4Namespace+"_allocation_failures_by_scope_total, by subnet: never add the two. "+
			"Each scope of a configured subnet Kea has counted no failure under is exported at 0 by default. "+
			sharedNetworkFailureHelp,
		"subnet", "scope")
	metricAllocFailBySubnetAndCause = counterStatisticMetric("_allocation_failures_by_subnet_and_cause_total",
		"The same address allocation failures as "+dhcp4Namespace+"_allocation_failures_by_cause_total, by subnet: never add the two, "+
			"nor this to "+dhcp4Namespace+"_allocation_failures_by_subnet_and_scope_total, a second partition of the same failures. "+
			"Each cause of a configured subnet Kea has counted no failure under is exported at 0 by default. "+
			sharedNetworkFailureHelp,
		"subnet", "cause")

	metricAssignments = counterStatisticMetric("_assignments_total",
		"Addresses assigned to clients since Kea started or the statistic was reset, server-wide: new leases and expired leases taken up again, not renewals. Kept across a configuration change.")
	metricAssignmentsBySubnet = counterStatisticMetric("_assignments_by_subnet_total",
		"The same assignments, by subnet: never add them to "+dhcp4Namespace+"_assignments_total. Kea resets these to 0 on every configuration change.",
		"subnet")
	metricLeasesReclaimed = counterStatisticMetric("_leases_reclaimed_total",
		"Expired leases Kea has reclaimed since it started or the statistic was reset, server-wide. Kept across a configuration change.")
	metricLeasesReclaimedBySubnet = counterStatisticMetric("_leases_reclaimed_by_subnet_total",
		"The same reclaimed leases, by subnet: never add them to "+dhcp4Namespace+"_leases_reclaimed_total. Kea resets these to 0 on every configuration change.",
		"subnet")
	metricDeclinedReclaimed = counterStatisticMetric("_declined_reclaimed_total",
		"Declined addresses Kea has returned to the pool after their probation since it started or the statistic was reset, server-wide. Each is also counted in "+dhcp4Namespace+"_leases_reclaimed_total, so never add the two. Kept across a configuration change.")
	metricDeclinedReclaimedBySubnet = counterStatisticMetric("_declined_reclaimed_by_subnet_total",
		"The same returned addresses, by subnet: never add them to "+dhcp4Namespace+"_declined_reclaimed_total. Kea resets these to 0 on every configuration change.",
		"subnet")
	metricLeaseReuses = counterStatisticMetric("_lease_reuses_total",
		"Requests and offers Kea answered from the client's existing lease without writing it to the lease database (lease caching), by subnet.",
		"subnet")
	metricReservationConflicts = counterStatisticMetric("_reservation_conflicts_total",
		"Times a client's reserved address was held by another client's lease, by the subnet of that lease.",
		"subnet")
)
