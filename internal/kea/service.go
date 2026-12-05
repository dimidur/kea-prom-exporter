package kea

// The Kea service the exporter scrapes, and the namespace the metrics that
// describe it are named in.
//
// One reason to change: the exporter supports another Kea service.

// SupportedService is the only Kea service the exporter implements.
const SupportedService = "dhcp4"

// ServiceNamespace prefixes every metric family that describes the Kea
// service rather than the exporter.
const ServiceNamespace = "kea_" + SupportedService
