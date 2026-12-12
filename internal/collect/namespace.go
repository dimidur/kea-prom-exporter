package collect

// The prefixes of the exporter's metric families.
//
// One reason to change: what the exporter's metric names are prefixed with.

const (
	// dhcp4Namespace prefixes the metric families that describe Kea's DHCPv4
	// service.
	dhcp4Namespace = "kea_dhcp4"
	// ExporterNamespace prefixes the metric families that describe the
	// exporter rather than Kea.
	ExporterNamespace = "kea_exporter"
)
