package scrapetest

// Reading what a scrape left: the metrics it exported. What it logged is
// read in logs.go.
//
// One reason to change: what a test needs to read of a scrape's metrics.

import (
	"iter"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// Gather registers sources on a pedantic registry, which also checks their
// descriptors, and returns what one scrape of them yields.
func Gather(t testing.TB, sources ...prometheus.Collector) []*dto.MetricFamily {
	t.Helper()
	reg := prometheus.NewPedanticRegistry()
	for _, source := range sources {
		if err := reg.Register(source); err != nil {
			t.Fatalf("register: %v", err)
			return nil
		}
	}
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
		return nil
	}
	return families
}

// CollectAll runs source.Collect with a reader already draining the channel,
// and returns everything it emitted. Collect writes synchronously, so a
// buffered channel with no concurrent reader deadlocks the moment the metric
// count exceeds the buffer, and the failure is a hung test with no output, not
// an assertion. Sizing a buffer "big enough" only moves the cliff.
func CollectAll(source prometheus.Collector) []prometheus.Metric {
	metrics := make(chan prometheus.Metric)
	var collected []prometheus.Metric
	done := make(chan struct{})
	go func() {
		defer close(done)
		for metric := range metrics {
			collected = append(collected, metric)
		}
	}()
	source.Collect(metrics)
	close(metrics)
	<-done
	return collected
}

// SumFamily totals every sample of the family called name in one scrape of
// source.
func SumFamily(t testing.TB, source prometheus.Collector, name string) float64 {
	t.Helper()
	return SumOf(Gather(t, source), name)
}

// SumOf totals every sample in the family called name.
func SumOf(families []*dto.MetricFamily, name string) float64 {
	var total float64
	for metric := range FamilyMetrics(families, name) {
		total += SampleValue(metric)
	}
	return total
}

// FamilySize is the number of series in the family called name: 0 when the
// family is absent, since a gathered family always has a series.
func FamilySize(families []*dto.MetricFamily, name string) int {
	size := 0
	for range FamilyMetrics(families, name) {
		size++
	}
	return size
}

// FamilyMetrics yields every series of the family called name.
func FamilyMetrics(families []*dto.MetricFamily, name string) iter.Seq[*dto.Metric] {
	return func(yield func(*dto.Metric) bool) {
		for _, family := range families {
			if family.GetName() != name {
				continue
			}
			for _, metric := range family.GetMetric() {
				if !yield(metric) {
					return
				}
			}
		}
	}
}

// ValuesByLabel is the family called name, as each series' value keyed by the
// value of its label called labelName.
func ValuesByLabel(families []*dto.MetricFamily, name, labelName string) map[string]float64 {
	values := map[string]float64{}
	for metric := range FamilyMetrics(families, name) {
		for _, label := range metric.GetLabel() {
			if label.GetName() == labelName {
				values[label.GetValue()] = SampleValue(metric)
			}
		}
	}
	return values
}

// SampleValue is the value of a counter or gauge series.
func SampleValue(metric *dto.Metric) float64 {
	return metric.GetCounter().GetValue() + metric.GetGauge().GetValue()
}
