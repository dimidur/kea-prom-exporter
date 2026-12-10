package status

// Multi-threading, the thread pool and the packet queue, from status-get's
// multi-threading fields.
//
// One reason to change: how Kea reports its threading, or what the exporter
// makes of it.

import (
	"encoding/json"

	"github.com/dimidur/kea-prom-exporter/internal/field"
	"github.com/prometheus/client_golang/prometheus"
)

// The fields the daemon's threading is read from.
const (
	multiThreadingField = "multi-threading-enabled"
	threadPoolField     = "thread-pool-size"
	queueSizeField      = "packet-queue-size"
	queueStatsField     = "packet-queue-statistics"
)

// threadingSizes are the fields that hold a size of the daemon's threading,
// and the family each is exported as, as Kea reports it.
var threadingSizes = []numberField{
	{threadPoolField, threadPoolSize, asReported},
	{queueSizeField, packetQueueCapacity, asReported},
}

// queueWindows are the windows, in packets, Kea averages the packet queue's
// length over, in the order it lists the averages.
var queueWindows = []string{"10", "100", "1000"}

// emitThreading sends whether the daemon runs multi-threaded, and its pool
// size, queue capacity and average queue length per window. Kea sends the
// last three only while multi-threaded, so a single-threaded daemon has them
// absent rather than 0. Each field is read on its own.
func emitThreading(out chan<- prometheus.Metric, arguments map[string]json.RawMessage, unhandled noter) {
	if enabled, ok := field.Read[bool](arguments[multiThreadingField], multiThreadingField, unhandled); ok {
		out <- prometheus.MustNewConstMetric(multiThreadingEnabled, prometheus.GaugeValue, boolToFloat64(enabled))
	}
	for _, size := range threadingSizes {
		emitNumber(out, arguments, size, unhandled)
	}
	emitQueueAverages(out, arguments[queueStatsField], unhandled)
}

// emitQueueAverages sends the queue's average length over each window from
// raw, the list of averages. A list of another length cannot be matched to
// the windows, so it sends nothing and is noted. A null average is one left
// out, as a null field is, so its window sends nothing rather than a 0.
func emitQueueAverages(out chan<- prometheus.Metric, raw json.RawMessage, unhandled noter) {
	averages, ok := field.Read[[]*float64](raw, queueStatsField, unhandled)
	if !ok {
		return
	}
	if len(averages) != len(queueWindows) {
		unhandled.Note(queueStatsField)
		return
	}
	for i, window := range queueWindows {
		if average := averages[i]; average != nil {
			out <- prometheus.MustNewConstMetric(packetQueueLengthAverage, prometheus.GaugeValue, *average, window)
		}
	}
}
