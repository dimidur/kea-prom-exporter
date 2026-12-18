package main

import (
	"errors"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// Collectors that show where they were registered.

// runtimeProbe stands in for a runtime collector: wherever it is registered,
// /metrics carries the sample runtime_probe 1.
func runtimeProbe() prometheus.Collector {
	probe := prometheus.NewGauge(prometheus.GaugeOpts{Name: "runtime_probe", Help: "Stands in for a runtime collector."})
	probe.Set(1)
	return probe
}

// assertAlreadyRegistered fails the test unless reg refuses second because an
// equal collector is already registered, which is how a test sees that one
// is.
func assertAlreadyRegistered(t *testing.T, reg prometheus.Registerer, name string, second prometheus.Collector) {
	t.Helper()
	var already prometheus.AlreadyRegisteredError
	if err := reg.Register(second); !errors.As(err, &already) {
		t.Errorf("registering a second %s collector: err = %v, want AlreadyRegisteredError", name, err)
	}
}
