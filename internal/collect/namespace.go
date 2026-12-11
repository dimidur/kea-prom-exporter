package collect

// The prefixes of the metric families the scrapers export.
//
// One reason to change: what the scrapers' metric names are prefixed with.

const (
	// dhcp4Namespace prefixes the metric families that describe Kea's DHCPv4
	// service.
	dhcp4Namespace = "kea_dhcp4"
	// exporterNamespace prefixes the metric families that describe the
	// exporter rather than Kea.
	exporterNamespace = "kea_exporter"
)
