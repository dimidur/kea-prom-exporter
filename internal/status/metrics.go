package status

// The metric families status-get's own fields are exported as, and the count
// of fields the part cannot read.
//
// One reason to change: what the exporter calls the daemon's health metrics,
// or how it describes them.

import (
	"github.com/dimidur/kea-prom-exporter/internal/kea"
	"github.com/dimidur/kea-prom-exporter/internal/scrape"
	"github.com/dimidur/kea-prom-exporter/internal/stateset"
	"github.com/prometheus/client_golang/prometheus"
)

var (
	socketsState = stateset.NewFamily(kea.ServiceNamespace+"_sockets_state",
		"State of the daemon's DHCP sockets, all of them together: 1 for the current state, 0 for the others.",
		path(socketsField, socketsStatusKey), knownSocketStates)
	socketsErrors = prometheus.NewDesc(kea.ServiceNamespace+"_sockets_errors",
		"Number of errors Kea reports across the daemon's DHCP sockets; 0 when they are ready.", nil, nil)
	serviceEnabled = prometheus.NewDesc(kea.ServiceNamespace+"_service_enabled",
		"1 when the DHCP service is enabled, 0 when Kea holds it disabled; "+kea.ServiceNamespace+"_service_disabled_by says why.",
		nil, nil)
	serviceDisabledBy = prometheus.NewDesc(kea.ServiceNamespace+"_service_disabled_by",
		"1 for each reason Kea holds the DHCP service disabled for, else 0; several can hold at once.",
		[]string{"reason"}, nil)
	startTime = prometheus.NewDesc(kea.ServiceNamespace+"_start_time_seconds",
		"When the daemon started, as a Unix timestamp; absent until Kea knows it.", nil, nil)
	configLoadTime = prometheus.NewDesc(kea.ServiceNamespace+"_config_load_time_seconds",
		"When the daemon last committed a configuration, as a Unix timestamp; absent until Kea knows it.", nil, nil)
	multiThreadingEnabled = prometheus.NewDesc(kea.ServiceNamespace+"_multi_threading_enabled",
		"1 when the daemon runs multi-threaded, else 0.", nil, nil)
	threadPoolSize = prometheus.NewDesc(kea.ServiceNamespace+"_thread_pool_size",
		"Threads in the daemon's packet-processing pool; absent when it runs single-threaded.", nil, nil)
	packetQueueCapacity = prometheus.NewDesc(kea.ServiceNamespace+"_packet_queue_capacity",
		"Packets the daemon's queue holds before it drops the oldest, 0 meaning unlimited; absent when it runs single-threaded.",
		nil, nil)
	packetQueueLengthAverage = prometheus.NewDesc(kea.ServiceNamespace+"_packet_queue_length_average",
		"Decaying average of the daemon's packet queue length over roughly the last N packets, N being the window label; absent when it runs single-threaded.",
		[]string{"window"}, nil)
)

// unhandledFields counts the distinct fields of status-get, and states in
// them, the part cannot read.
var unhandledFields = prometheus.NewDesc(scrape.ExporterNamespace+"_unhandled_status_fields",
	"Number of distinct fields of Kea's status-get reply, or states in them, seen that this exporter cannot read: a state it does not know, or a value of the wrong type or shape.",
	nil, nil)

// healthFamilies is every family status-get's own fields are exported as, and
// the unhandled count, in the order they are described.
var healthFamilies = []*prometheus.Desc{
	socketsState.Desc(), socketsErrors, serviceEnabled, serviceDisabledBy,
	startTime, configLoadTime,
	multiThreadingEnabled, threadPoolSize, packetQueueCapacity, packetQueueLengthAverage,
	unhandledFields,
}
