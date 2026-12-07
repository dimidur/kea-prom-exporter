package stateset_test

import (
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/dimidur/kea-prom-exporter/internal/stateset"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for family.go: exporting a changing state as one series per state.

// keyRecorder is a noter that records each key noted, in order.
type keyRecorder []string

// Note records key.
func (r *keyRecorder) Note(key string) { *r = append(*r, key) }

// family is a StateSet of two known states.
var family = stateset.NewFamily("test_state", "Test state.", "test.state", []string{"up", "down"})

// collector is a prometheus.Collector that emits family once for current.
// labelValues are the values of the family's own labels, those before
// "state".
type collector struct {
	family      stateset.Family
	current     string
	notes       *keyRecorder
	labelValues []string
}

// Describe sends the family.
func (c collector) Describe(out chan<- *prometheus.Desc) { out <- c.family.Desc() }

// Collect emits current.
func (c collector) Collect(out chan<- prometheus.Metric) {
	c.family.Emit(out, c.current, c.notes, c.labelValues...)
}

func TestTheLabelsOfAFamilyAreOnEverySeries(t *testing.T) {
	// A state held per thing, such as per HA relationship, carries that
	// thing's labels on every series, the unknown state's included, so each
	// thing's states stay a set of their own.

	// Arrange
	peered := stateset.NewFamily("test_state", "Test state.", "test.state", []string{"up", "down"}, "peer")
	notes := &keyRecorder{}
	expected := `test_state{peer="a",state="down"} 0
test_state{peer="a",state="draining"} 1
test_state{peer="a",state="up"} 0
`

	// Act
	families := promtest.Gather(t, collector{family: peered, current: "draining", notes: notes, labelValues: []string{"a"}})

	// Assert
	if got := promtest.Series(t, families, "test_state"); got != expected {
		t.Errorf("labelled state set:\n%s\nwant:\n%s", got, expected)
	}
	if want := (keyRecorder{"test.state=draining"}); !slices.Equal(*notes, want) {
		t.Errorf("noted %q, want %q", *notes, want)
	}
}

func TestEveryKnownStateHasASeriesAndOnlyTheCurrentOneIsOne(t *testing.T) {
	// A state that changes is a series that turns to 1, not one that
	// appears, so every known state is present on every scrape.

	// Arrange
	notes := &keyRecorder{}
	expected := `test_state{state="down"} 0
test_state{state="up"} 1
`

	// Act
	families := promtest.Gather(t, collector{family: family, current: "up", notes: notes})

	// Assert
	if got := promtest.Series(t, families, "test_state"); got != expected {
		t.Errorf("state set:\n%s\nwant:\n%s", got, expected)
	}
	if len(*notes) != 0 {
		t.Errorf("noted %q for a known state, want nothing", *notes)
	}
}

func TestAnUnknownStateIsOneMoreSeriesAndNoted(t *testing.T) {
	// A state a later Kea adds shows up as its own series at 1, beside the
	// known ones at 0, and is noted with the field it came in, so it is
	// neither lost nor mistaken for a known one.

	// Arrange
	notes := &keyRecorder{}
	expected := `test_state{state="down"} 0
test_state{state="draining"} 1
test_state{state="up"} 0
`

	// Act
	families := promtest.Gather(t, collector{family: family, current: "draining", notes: notes})

	// Assert
	if got := promtest.Series(t, families, "test_state"); got != expected {
		t.Errorf("state set:\n%s\nwant:\n%s", got, expected)
	}
	if want := (keyRecorder{"test.state=draining"}); !slices.Equal(*notes, want) {
		t.Errorf("noted %q, want %q", *notes, want)
	}
}

func TestAnEmptyStateSendsNothing(t *testing.T) {
	// An empty state is no state to report, and a series set of all zeroes
	// would claim the thing is in none of the known states.

	// Arrange
	notes := &keyRecorder{}

	// Act
	metrics := promtest.CollectAll(collector{family: family, current: "", notes: notes})

	// Assert
	if len(metrics) != 0 || len(*notes) != 0 {
		t.Errorf("sent %d metrics and noted %q for an empty state, want nothing", len(metrics), *notes)
	}
}

func TestAFamilyKeepsTheStatesItWasMadeWith(t *testing.T) {
	// The known states are part of the family's description, so a caller
	// reusing its slice afterwards must not change what the family exports.

	// Arrange
	states := []string{"up", "down"}
	kept := stateset.NewFamily("test_state", "Test state.", "test.state", states)
	states[0] = "changed"
	notes := &keyRecorder{}

	// Act
	metrics := promtest.CollectAll(collector{family: kept, current: "up", notes: notes})

	// Assert
	if len(metrics) != 2 || len(*notes) != 0 {
		t.Errorf("sent %d series and noted %q for a known state, want its 2 series and nothing", len(metrics), *notes)
	}
}

func TestAFamilyKeepsTheLabelNamesItWasMadeWith(t *testing.T) {
	// The label names are part of the family's description too. A slice
	// with room to spare would otherwise share its array with the family's,
	// so a caller appending to it afterwards would rename the family's
	// labels.

	// Arrange
	labelNames := make([]string, 1, 2)
	labelNames[0] = "peer"
	kept := stateset.NewFamily("test_state", "Test state.", "test.state", []string{"up", "down"}, labelNames...)
	_ = append(labelNames, "zone")
	notes := &keyRecorder{}
	expected := `test_state{peer="a",state="down"} 0
test_state{peer="a",state="up"} 1
`

	// Act
	families := promtest.Gather(t, collector{family: kept, current: "up", notes: notes, labelValues: []string{"a"}})

	// Assert
	if got := promtest.Series(t, families, "test_state"); got != expected {
		t.Errorf("state set after the label names' slice was reused:\n%s\nwant:\n%s", got, expected)
	}
}
