// Package promtest reads what Prometheus collectors yield and describe: the
// families one scrape gathers, their series, labels and values, one collected
// metric as a registry would write it, and the names of the families a
// collector describes.
package promtest

// Reading gathered metrics, a scrape's families, their series, labels and
// values, and one collected metric as a registry would write it out.
//
// One reason to change: how gathered and collected metrics are read.

import (
	"iter"
	"slices"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
)

// Gather registers sources on a pedantic registry, which also checks their
// descriptors, and returns what one scrape of them yields.
func Gather(t testing.TB, sources ...prometheus.Collector) []*dto.MetricFamily {
	t.Helper()
	registry := prometheus.NewPedanticRegistry()
	for _, source := range sources {
		if err := registry.Register(source); err != nil {
			t.Fatalf("register: %v", err)
			return nil
		}
	}
	families, err := registry.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
		return nil
	}
	return families
}

// CollectAll runs source.Collect with a reader draining the channel, and
// returns everything it emitted. Collect writes synchronously, so a buffered
// channel with no concurrent reader deadlocks the moment the metric count
// exceeds the buffer, and the failure is a hung test with no output, not an
// assertion. Sizing a buffer "big enough" only moves the cliff.
func CollectAll(source prometheus.Collector) []prometheus.Metric {
	return drain(source.Collect)
}

// SumGathered gathers source once and totals every sample of the family
// called name.
func SumGathered(t testing.TB, source prometheus.Collector, name string) float64 {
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
		if value, ok := Labels(metric)[labelName]; ok {
			values[value] = SampleValue(metric)
		}
	}
	return values
}

// LabelValues is the value of the label called labelName of each series of
// the family called name that has it, in the order families holds them.
func LabelValues(families []*dto.MetricFamily, name, labelName string) []string {
	var values []string
	for metric := range FamilyMetrics(families, name) {
		if value, ok := Labels(metric)[labelName]; ok {
			values = append(values, value)
		}
	}
	return values
}

// Series is the series of the families called names, one line each in the
// text format, name{labels} value, each ending in a newline, in the order of
// families and without HELP or TYPE lines. A name families lacks gives no
// line.
func Series(t testing.TB, families []*dto.MetricFamily, names ...string) string {
	t.Helper()
	var series strings.Builder
	for _, family := range families {
		if !slices.Contains(names, family.GetName()) {
			continue
		}
		var text strings.Builder
		if _, err := expfmt.MetricFamilyToText(&text, family); err != nil {
			t.Fatalf("write %s as text: %v", family.GetName(), err)
			return ""
		}
		for line := range strings.Lines(text.String()) {
			if !strings.HasPrefix(line, "#") {
				series.WriteString(line)
			}
		}
	}
	return series.String()
}

// Labels is the labels of a series, by name.
func Labels(metric *dto.Metric) map[string]string {
	labels := map[string]string{}
	for _, label := range metric.GetLabel() {
		labels[label.GetName()] = label.GetValue()
	}
	return labels
}

// SampleValue is the value of a counter or gauge series.
func SampleValue(metric *dto.Metric) float64 {
	return metric.GetCounter().GetValue() + metric.GetGauge().GetValue()
}

// Written is metric as a registry would write it out. A metric that cannot
// be written fails the test.
func Written(t testing.TB, metric prometheus.Metric) *dto.Metric {
	t.Helper()
	var written dto.Metric
	if err := metric.Write(&written); err != nil {
		t.Fatalf("write %v: %v", metric.Desc(), err)
		return nil
	}
	return &written
}

// Value is the value of metric, a counter or gauge, as a registry would
// write it out.
func Value(t testing.TB, metric prometheus.Metric) float64 {
	t.Helper()
	return SampleValue(Written(t, metric))
}
