package collect

import (
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
)

// Tests for scrapers.go that need the round as a prometheus.Collector, which
// only this package reaches: what the scrapers describe against what they
// yield.

func TestEveryFamilyIsDescribedOnceAndAHealthyKeaYieldsEach(t *testing.T) {
	// A family left out of Describe is emitted but never described, which the
	// pedantic registry promtest.Gather uses rejects. This pins the rest:
	// each family is described once, and a healthy Kea yields every family
	// described, so no description outlives the family it was for, with the
	// lease export off and on.
	tests := []struct {
		name    string
		options Options
	}{
		{"the lease export off", Options{}},
		{"the all lease export", leaseOptions(leaseInterval)},
		{"the active lease export", activeOptions(leaseInterval)},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newPagingKea(t, leaseAddresses...)
			collector := NewRoundRunner(kea, testCase.options, logtest.QuietLogger, clocktest.Stopped).collectorFor(t.Context())

			// Act
			described := promtest.DescribedNames(t, collector)
			families := promtest.Gather(t, collector)

			// Assert
			counts := map[string]int{}
			for _, name := range described {
				counts[name]++
			}
			for name, count := range counts {
				if count != 1 {
					t.Errorf("%s is described %d times, want once", name, count)
				}
			}
			var yielded []string
			for _, family := range families {
				yielded = append(yielded, family.GetName())
			}
			if want := slices.Sorted(maps.Keys(counts)); !slices.Equal(slices.Sorted(slices.Values(yielded)), want) {
				t.Errorf("a healthy Kea yields %v, want every family described: %v", slices.Sorted(slices.Values(yielded)), want)
			}
		})
	}
}

func TestALeaseExportNoExportHasStopsTheExporterAtStart(t *testing.T) {
	// Only a value no name sets can reach the factory without an export of
	// its own; building the scrapers then panics, so the exporter stops at
	// start rather than run without the export asked for.

	// Arrange
	options := Options{Leases: LeaseOptions{Export: LeaseExport(len(LeaseExportNames()))}}

	// Act
	recovered := panicOf(func() { newScrapers(options, clocktest.Stopped) })

	// Assert
	if err, _ := recovered.(error); !errors.Is(err, errNoSuchLeaseExport) {
		t.Errorf("newScrapers panicked with %v, want errNoSuchLeaseExport", recovered)
	}
}
