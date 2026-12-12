package collect

// The metric families status-get's own fields are exported as.
//
// One reason to change: what the exporter calls the daemon's health metrics,
// or how it describes them.

import "github.com/prometheus/client_golang/prometheus"

var (
	socketsState = newStateSet(dhcp4Namespace+"_sockets_state",
		"State of the daemon's DHCP sockets, all of them together: 1 for the current state, 0 for the others.",
		fieldPath(socketsField, socketsStatusKey), knownSocketStates)
	socketsErrors = prometheus.NewDesc(dhcp4Namespace+"_sockets_errors",
		"Number of errors Kea reports across the daemon's DHCP sockets; 0 when they are ready.", nil, nil)
	serviceEnabled = prometheus.NewDesc(dhcp4Namespace+"_service_enabled",
		"1 when the DHCP service is enabled, 0 when Kea holds it disabled; "+dhcp4Namespace+"_service_disabled_by says why.",
		nil, nil)
	serviceDisabledBy = prometheus.NewDesc(dhcp4Namespace+"_service_disabled_by",
		"1 for each reason Kea holds the DHCP service disabled for, else 0; several can hold at once.",
		[]string{"reason"}, nil)
	startTime = prometheus.NewDesc(dhcp4Namespace+"_start_time_seconds",
		"When the daemon started, as a Unix timestamp; absent until Kea knows it.", nil, nil)
	configLoadTime = prometheus.NewDesc(dhcp4Namespace+"_config_load_time_seconds",
		"When the daemon last committed a configuration, as a Unix timestamp; absent until Kea knows it.", nil, nil)
	multiThreadingEnabled = prometheus.NewDesc(dhcp4Namespace+"_multi_threading_enabled",
		"1 when the daemon runs multi-threaded, else 0.", nil, nil)
	threadPoolSize = prometheus.NewDesc(dhcp4Namespace+"_thread_pool_size",
		"Threads in the daemon's packet-processing pool; absent when it runs single-threaded.", nil, nil)
	packetQueueCapacity = prometheus.NewDesc(dhcp4Namespace+"_packet_queue_capacity",
		"Items the daemon's packet queue holds before it drops the oldest, 0 meaning unlimited; absent when it runs single-threaded.",
		nil, nil)
	packetQueueLengthAverage = prometheus.NewDesc(dhcp4Namespace+"_packet_queue_length_average",
		"Decaying average of the daemon's packet queue length, sampled each time a worker takes an item off the queue, over roughly the last N items, N being the window label; absent when it runs single-threaded.",
		[]string{"window"}, nil)
)

// daemonFamilies is every family status-get's own fields are exported as, in
// a fixed order.
var daemonFamilies = []*prometheus.Desc{
	socketsState.descriptor(), socketsErrors, serviceEnabled, serviceDisabledBy,
	startTime, configLoadTime,
	multiThreadingEnabled, threadPoolSize, packetQueueCapacity, packetQueueLengthAverage,
}
