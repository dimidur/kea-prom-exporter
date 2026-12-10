package promtest

import (
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/tbtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for describe.go: the names of the families collectors describe.

func TestDescribedNamesAreEveryFamilyInTheOrderSent(t *testing.T) {
	// A test compares every family a collector describes, so one described
	// twice or one too many shows, and the order the sources sent them in. A
	// name may hold any UTF-8, a quote included, and is read whole.

	// Arrange
	first := fixedCollector{families: []*prometheus.Desc{
		prometheus.NewDesc("b_total", "B.", nil, nil),
		prometheus.NewDesc(`a"quoted_total`, "A.", nil, nil),
	}}
	second := fixedCollector{families: []*prometheus.Desc{
		prometheus.NewDesc("b_total", "B.", nil, nil),
		prometheus.NewDesc("ä_total", "Ä.", nil, nil),
	}}

	// Act
	names := DescribedNames(t, first, second)

	// Assert
	if want := []string{"b_total", `a"quoted_total`, "b_total", "ä_total"}; !slices.Equal(names, want) {
		t.Errorf("DescribedNames = %q, want %q", names, want)
	}
}

// finishingCollector describes its families, then closes finished.
type finishingCollector struct {
	fixedCollector
	finished chan struct{}
}

// Describe sends the families and closes finished once it has.
func (c finishingCollector) Describe(out chan<- *prometheus.Desc) {
	c.fixedCollector.Describe(out)
	close(c.finished)
}

func TestDescribedNamesFailTheTestOnADescriptorWithAnErrorOrNoName(t *testing.T) {
	// A descriptor that carries an error, or has no family name to compare,
	// is a failed test. The failure comes once Describe has sent everything,
	// so no Describe is left blocked on the channel.
	tests := map[string]*prometheus.Desc{
		"with no name and no error": {},
		"with a name and an error":  prometheus.NewDesc("bad_total", "Bad.", []string{"__reserved"}, nil),
	}
	for name, unusable := range tests {
		t.Run(name, func(t *testing.T) {
			// Arrange
			source := finishingCollector{
				fixedCollector: fixedCollector{families: []*prometheus.Desc{
					unusable,
					prometheus.NewDesc("after_total", "After.", nil, nil),
				}},
				finished: make(chan struct{}),
			}
			recorder := &tbtest.Recording{TB: t}

			// Act
			names := DescribedNames(recorder, source)

			// Assert
			if len(recorder.Failures) != 1 || names != nil {
				t.Errorf("DescribedNames returned %q and failed %d times, want nil and one failure", names, len(recorder.Failures))
			}
			select {
			case <-source.finished:
			default:
				t.Error("DescribedNames returned before Describe did")
			}
		})
	}
}

func TestFamilyNameIsEmptyForTextWithoutOne(t *testing.T) {
	// Text that is not a descriptor's, as a later client_golang might print
	// one, holds no name rather than a wrong one.

	// Arrange
	text := `Desc{name: "a_total"}`

	// Act
	name := familyName(text)

	// Assert
	if name != "" {
		t.Errorf("familyName = %q, want none", name)
	}
}
