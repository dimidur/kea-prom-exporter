package collect

// The metric families the lease export is reported as.
//
// One reason to change: what the exporter calls the lease families, or how
// it describes them.

import "github.com/prometheus/client_golang/prometheus"

var (
	// leaseExpiry is when a lease expires, labelled by what identifies it.
	leaseExpiry = prometheus.NewDesc(dhcp4Namespace+"_lease_expiry_time_seconds",
		"When the lease expires, as a Unix timestamp; +Inf for a lease that never expires. "+
			"client_id is empty when Kea keeps none for the lease. Read from Kea in pages, so it lags "+
			"Kea by about the lease refresh interval.",
		[]string{"ip", "mac", "client_id", "hostname", "subnet"}, nil)
	// leaseTableReadTime is when the last read of Kea's whole lease table
	// ended.
	leaseTableReadTime = prometheus.NewDesc(ExporterNamespace+"_lease_table_read_time_seconds",
		"When the exporter last finished reading Kea's whole lease table, as a Unix timestamp; "+
			"absent until it first has.",
		nil, nil)
)
