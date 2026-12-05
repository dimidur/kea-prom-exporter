package main

import (
	"errors"
	"sync/atomic"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// Collectors that show where they were registered, and how often they were
// collected.

// countingCollector counts its collections.
type countingCollector struct {
	desc        *prometheus.Desc
	collections *atomic.Int32
}

// Describe sends the collector's only descriptor.
func (c countingCollector) Describe(out chan<- *prometheus.Desc) { out <- c.desc }

// Collect counts the collection and sends one sample.
func (c countingCollector) Collect(out chan<- prometheus.Metric) {
	c.collections.Add(1)
	out <- prometheus.MustNewConstMetric(c.desc, prometheus.GaugeValue, 1)
}

// runtimeProbe stands in for a runtime collector: wherever it is registered,
// /metrics carries the sample runtimeProbeSample.
func runtimeProbe() prometheus.Collector {
	return countingCollector{prometheus.NewDesc("runtime_probe", "Stands in for a runtime collector.", nil, nil), &atomic.Int32{}}
}

// runtimeProbeSample is the line runtimeProbe adds to /metrics.
const runtimeProbeSample = "runtime_probe 1"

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
