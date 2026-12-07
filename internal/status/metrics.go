package status

// The metric families status-get's own fields are exported as, and the count
// of fields that cannot be read.
//
// One reason to change: what the exporter calls the daemon's health metrics,
// or how it describes them.

import (
	"github.com/dimidur/kea-prom-exporter/internal/stateset"
	"github.com/prometheus/client_golang/prometheus"
)

const (
	// namespace prefixes the metric families that describe Kea's DHCPv4
	// service.
	namespace = "kea_dhcp4"
	// exporterNamespace prefixes the metric families that describe the
	// exporter rather than Kea.
	exporterNamespace = "kea_exporter"
)

var (
	socketsState = stateset.NewFamily(namespace+"_sockets_state",
		"State of the daemon's DHCP sockets, all of them together: 1 for the current state, 0 for the others.",
		path(socketsField, socketsStatusKey), knownSocketStates)
	socketsErrors = prometheus.NewDesc(namespace+"_sockets_errors",
		"Number of errors Kea reports across the daemon's DHCP sockets; 0 when they are ready.", nil, nil)
	serviceEnabled = prometheus.NewDesc(namespace+"_service_enabled",
		"1 when the DHCP service is enabled, 0 when Kea holds it disabled; "+namespace+"_service_disabled_by says why.",
		nil, nil)
	serviceDisabledBy = prometheus.NewDesc(namespace+"_service_disabled_by",
		"1 for each reason Kea holds the DHCP service disabled for, else 0; several can hold at once.",
		[]string{"reason"}, nil)
	startTime = prometheus.NewDesc(namespace+"_start_time_seconds",
		"When the daemon started, as a Unix timestamp; absent until Kea knows it.", nil, nil)
	configLoadTime = prometheus.NewDesc(namespace+"_config_load_time_seconds",
		"When the daemon last committed a configuration, as a Unix timestamp; absent until Kea knows it.", nil, nil)
	multiThreadingEnabled = prometheus.NewDesc(namespace+"_multi_threading_enabled",
		"1 when the daemon runs multi-threaded, else 0.", nil, nil)
	threadPoolSize = prometheus.NewDesc(namespace+"_thread_pool_size",
		"Threads in the daemon's packet-processing pool; absent when it runs single-threaded.", nil, nil)
	packetQueueCapacity = prometheus.NewDesc(namespace+"_packet_queue_capacity",
		"Packets the daemon's queue holds before it drops the oldest, 0 meaning unlimited; absent when it runs single-threaded.",
		nil, nil)
	packetQueueLengthAverage = prometheus.NewDesc(namespace+"_packet_queue_length_average",
		"Decaying average of the daemon's packet queue length over roughly the last N packets, N being the window label; absent when it runs single-threaded.",
		[]string{"window"}, nil)
)

// unhandledFields counts the distinct fields of status-get, and states in
// them, that cannot be read.
var unhandledFields = prometheus.NewDesc(exporterNamespace+"_unhandled_status_fields",
	"Number of distinct fields of Kea's status-get reply, or states in them, seen that this exporter cannot read: a state it does not know, or a value of the wrong type or shape.",
	nil, nil)

// healthFamilies is every family status-get's own fields are exported as, and
// the unhandled count, in a fixed order.
var healthFamilies = []*prometheus.Desc{
	socketsState.Desc(), socketsErrors, serviceEnabled, serviceDisabledBy,
	startTime, configLoadTime,
	multiThreadingEnabled, threadPoolSize, packetQueueCapacity, packetQueueLengthAverage,
	unhandledFields,
}
