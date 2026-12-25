package collect

// The metric families subnet identity is reported as, and how one subnet
// becomes a series.
//
// One reason to change: what the exporter calls the subnet identity
// families, which labels they carry, or how it describes them.

import (
	"slices"
	"strconv"

	"github.com/prometheus/client_golang/prometheus"
)

// subnetInfoReadTime is when subnet identity was last read from Kea, or
// found unchanged.
var subnetInfoReadTime = prometheus.NewDesc(ExporterNamespace+"_subnet_info_read_time_seconds",
	"When the exporter last read Kea's subnet identity or found it unchanged, as a Unix timestamp; "+
		"absent until it first has.",
	nil, nil)

// subnetInfo is the family of subnet identity, with the user-context keys
// its series carry as labels. Make one with newSubnetInfo; the zero value
// is not usable.
type subnetInfo struct {
	desc   *prometheus.Desc
	labels contextLabels
}

// newSubnetInfo returns the family of subnet identity whose series carry
// labels after the labels every subnet has.
func newSubnetInfo(labels contextLabels) subnetInfo {
	return subnetInfo{
		desc: prometheus.NewDesc(dhcp4Namespace+"_subnet_info",
			"Each subnet Kea is configured with, always 1: its ID, its prefix, the shared network it is in, "+
				"empty outside one, and the user-context values exported as labels. Read from Kea and cached, "+
				"so it lags Kea by about the subnet info refresh interval.",
			slices.Concat([]string{"subnet", "prefix", "shared_network"}, labels.names()), nil),
		labels: labels,
	}
}

// series returns subnet's identity as a series of the family, labelled in
// the order newSubnetInfo names the labels.
func (i subnetInfo) series(subnet subnetIdentity) prometheus.Metric {
	values := slices.Concat([]string{strconv.FormatUint(uint64(subnet.id), 10), subnet.prefix.String(), subnet.network},
		i.labels.values(subnet.context))
	return prometheus.MustNewConstMetric(i.desc, prometheus.GaugeValue, 1, values...)
}
