package collect

import (
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for stateset.go: exporting a changing state as one series per state.

// upDown is a StateSet of two known states.
var upDown = newStateSet("test_state", "Test state.", "test.state", []string{"up", "down"})

// stateSetCollector is a prometheus.Collector that emits set once for
// current. labelValues are the values of the set's own labels, those before
// "state".
type stateSetCollector struct {
	set         stateSet
	current     string
	notes       *collecttest.KeyRecorder
	labelValues []string
}

// Describe sends the set's family.
func (c stateSetCollector) Describe(out chan<- *prometheus.Desc) { out <- c.set.descriptor() }

// Collect emits current.
func (c stateSetCollector) Collect(out chan<- prometheus.Metric) {
	c.set.emit(out, c.current, c.notes, c.labelValues...)
}

func TestTheLabelsOfAStateSetAreOnEverySeries(t *testing.T) {
	// A state held per thing, such as per HA relationship, carries that
	// thing's labels on every series, the unknown state's included, so each
	// thing's states stay a set of their own.

	// Arrange
	peered := newStateSet("test_state", "Test state.", "test.state", []string{"up", "down"}, "peer")
	notes := &collecttest.KeyRecorder{}
	expected := `test_state{peer="a",state="down"} 0
test_state{peer="a",state="draining"} 1
test_state{peer="a",state="up"} 0
`

	// Act
	families := promtest.Gather(t, stateSetCollector{set: peered, current: "draining", notes: notes, labelValues: []string{"a"}})

	// Assert
	if got := promtest.Series(t, families, "test_state"); got != expected {
		t.Errorf("labelled state set:\n%s\nwant:\n%s", got, expected)
	}
	if want := []string{"test.state=draining"}; !slices.Equal(notes.Keys, want) {
		t.Errorf("noted %q, want %q", notes.Keys, want)
	}
}

func TestEveryKnownStateHasASeriesAndOnlyTheCurrentOneIsOne(t *testing.T) {
	// A state that changes is a series that turns to 1, not one that
	// appears, so every known state is present on every scrape.

	// Arrange
	notes := &collecttest.KeyRecorder{}
	expected := `test_state{state="down"} 0
test_state{state="up"} 1
`

	// Act
	families := promtest.Gather(t, stateSetCollector{set: upDown, current: "up", notes: notes})

	// Assert
	if got := promtest.Series(t, families, "test_state"); got != expected {
		t.Errorf("state set:\n%s\nwant:\n%s", got, expected)
	}
	if len(notes.Keys) != 0 {
		t.Errorf("noted %q for a known state, want nothing", notes.Keys)
	}
}

func TestAnUnknownStateIsOneMoreSeriesAndNoted(t *testing.T) {
	// A state a later Kea adds shows up as its own series at 1, beside the
	// known ones at 0, and is noted with the field it came in, so it is
	// neither lost nor mistaken for a known one.

	// Arrange
	notes := &collecttest.KeyRecorder{}
	expected := `test_state{state="down"} 0
test_state{state="draining"} 1
test_state{state="up"} 0
`

	// Act
	families := promtest.Gather(t, stateSetCollector{set: upDown, current: "draining", notes: notes})

	// Assert
	if got := promtest.Series(t, families, "test_state"); got != expected {
		t.Errorf("state set:\n%s\nwant:\n%s", got, expected)
	}
	if want := []string{"test.state=draining"}; !slices.Equal(notes.Keys, want) {
		t.Errorf("noted %q, want %q", notes.Keys, want)
	}
}

func TestAnEmptyStateSendsNothing(t *testing.T) {
	// An empty state is no state to report, and a series set of all zeroes
	// would claim the thing is in none of the known states.

	// Arrange
	notes := &collecttest.KeyRecorder{}

	// Act
	metrics := promtest.CollectAll(stateSetCollector{set: upDown, current: "", notes: notes})

	// Assert
	if len(metrics) != 0 || len(notes.Keys) != 0 {
		t.Errorf("sent %d metrics and noted %q for an empty state, want nothing", len(metrics), notes.Keys)
	}
}

func TestAStateSetKeepsTheStatesItWasMadeWith(t *testing.T) {
	// The known states are part of the set's description, so a caller
	// reusing its slice afterwards must not change what the set exports.

	// Arrange
	states := []string{"up", "down"}
	kept := newStateSet("test_state", "Test state.", "test.state", states)
	states[0] = "changed"
	notes := &collecttest.KeyRecorder{}

	// Act
	metrics := promtest.CollectAll(stateSetCollector{set: kept, current: "up", notes: notes})

	// Assert
	if len(metrics) != 2 || len(notes.Keys) != 0 {
		t.Errorf("sent %d series and noted %q for a known state, want its 2 series and nothing", len(metrics), notes.Keys)
	}
}

func TestAStateSetKeepsTheLabelNamesItWasMadeWith(t *testing.T) {
	// The label names are part of the set's description too. A slice with
	// room to spare would otherwise share its array with the set's, so a
	// caller appending to it afterwards would rename the set's labels.

	// Arrange
	labelNames := make([]string, 1, 2)
	labelNames[0] = "peer"
	kept := newStateSet("test_state", "Test state.", "test.state", []string{"up", "down"}, labelNames...)
	_ = append(labelNames, "zone")
	notes := &collecttest.KeyRecorder{}
	expected := `test_state{peer="a",state="down"} 0
test_state{peer="a",state="up"} 1
`

	// Act
	families := promtest.Gather(t, stateSetCollector{set: kept, current: "up", notes: notes, labelValues: []string{"a"}})

	// Assert
	if got := promtest.Series(t, families, "test_state"); got != expected {
		t.Errorf("state set after the label names' slice was reused:\n%s\nwant:\n%s", got, expected)
	}
}
