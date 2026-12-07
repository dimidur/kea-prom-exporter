package status_test

import (
	"maps"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for sockets.go: the state of the daemon's DHCP sockets.

func TestHealthyCapturesReportReadySockets(t *testing.T) {
	// Every status-get capture is of a daemon listening normally: ready,
	// with no errors, and every other known state present at 0.
	for _, name := range statusCaptures {
		t.Run(name, func(t *testing.T) {
			// Arrange
			collector := collectorOf(keatest.Arguments(t, name))

			// Act
			families := collecttest.Gather(t, collector)

			// Assert
			want := map[string]float64{"ready": 1, "retrying": 0, "failed": 0}
			if got := collecttest.ValuesByLabel(families, "kea_dhcp4_sockets_state", "state"); !maps.Equal(got, want) {
				t.Errorf("sockets_state = %v, want %v", got, want)
			}
			if got := collecttest.FamilySize(families, "kea_dhcp4_sockets_errors"); got != 1 {
				t.Errorf("%d sockets_errors series, want 1", got)
			}
			if got := collecttest.SumOf(families, "kea_dhcp4_sockets_errors"); got != 0 {
				t.Errorf("sockets_errors = %v, want 0", got)
			}
		})
	}
}

func TestSocketStateAndErrorsAreReported(t *testing.T) {
	// A daemon that cannot open its sockets says so in the state, and the
	// number of errors Kea lists tells one failing interface from many.
	tests := []struct {
		state      string
		errors     []string
		wantErrors float64
	}{
		{"retrying", []string{"a", "b"}, 2},
		{"failed", []string{"a"}, 1},
	}
	for _, testCase := range tests {
		t.Run(testCase.state, func(t *testing.T) {
			// Arrange
			collector := collectorOf(derived(t, func(arguments map[string]any) {
				sockets := objectAt(arguments, "sockets")
				sockets["status"] = testCase.state
				sockets["errors"] = testCase.errors
			}))

			// Act
			families := collecttest.Gather(t, collector)

			// Assert
			states := collecttest.ValuesByLabel(families, "kea_dhcp4_sockets_state", "state")
			if states[testCase.state] != 1 || collecttest.SumOf(families, "kea_dhcp4_sockets_state") != 1 {
				t.Errorf("sockets_state = %v, want only %s at 1", states, testCase.state)
			}
			if got := collecttest.SumOf(families, "kea_dhcp4_sockets_errors"); got != testCase.wantErrors {
				t.Errorf("sockets_errors = %v, want %v", got, testCase.wantErrors)
			}
		})
	}
}

func TestAnUnknownSocketStateIsAnExtraSeries(t *testing.T) {
	// A socket state a later Kea adds is exported beside the known ones and
	// counted as unhandled, so it shows up rather than vanishing.

	// Arrange
	collector := collectorOf(derived(t, func(arguments map[string]any) {
		objectAt(arguments, "sockets")["status"] = "draining"
	}))

	// Act
	families := collecttest.Gather(t, collector)

	// Assert
	want := map[string]float64{"ready": 0, "retrying": 0, "failed": 0, "draining": 1}
	if got := collecttest.ValuesByLabel(families, "kea_dhcp4_sockets_state", "state"); !maps.Equal(got, want) {
		t.Errorf("sockets_state = %v, want %v", got, want)
	}
	if got := collecttest.SumOf(families, "kea_exporter_unhandled_status_fields"); got != 1 {
		t.Errorf("unhandled_status_fields = %v, want 1", got)
	}
}

func TestUnreadableSocketsCostOnlyTheSeriesTheyFeed(t *testing.T) {
	// Absent sockets are left out, not reported as a state; sockets of the
	// wrong shape, or a malformed part of them, cost only the series they
	// feed, and are counted as unhandled. A null error list is no list,
	// which Kea sends only when there are no errors: 0, and nothing counted.
	tests := []struct {
		name          string
		edit          func(arguments map[string]any)
		wantStates    int
		wantErrors    int
		wantUnhandled float64
	}{
		{"absent", func(arguments map[string]any) { delete(arguments, "sockets") }, 0, 0, 0},
		{"not an object", func(arguments map[string]any) { arguments["sockets"] = "x" }, 0, 0, 1},
		{"a status of the wrong type", func(arguments map[string]any) {
			objectAt(arguments, "sockets")["status"] = 1
		}, 0, 1, 1},
		{"errors of the wrong type", func(arguments map[string]any) {
			sockets := objectAt(arguments, "sockets")
			sockets["status"] = "failed"
			sockets["errors"] = "x"
		}, 3, 0, 1},
		{"null errors", func(arguments map[string]any) {
			objectAt(arguments, "sockets")["errors"] = nil
		}, 3, 1, 0},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			collector := collectorOf(derived(t, testCase.edit))

			// Act
			families := collecttest.Gather(t, collector)

			// Assert
			if got := collecttest.FamilySize(families, "kea_dhcp4_sockets_state"); got != testCase.wantStates {
				t.Errorf("%d sockets_state series, want %d", got, testCase.wantStates)
			}
			if got := collecttest.FamilySize(families, "kea_dhcp4_sockets_errors"); got != testCase.wantErrors {
				t.Errorf("%d sockets_errors series, want %d", got, testCase.wantErrors)
			}
			if got := collecttest.SumOf(families, "kea_exporter_unhandled_status_fields"); got != testCase.wantUnhandled {
				t.Errorf("unhandled_status_fields = %v, want %v", got, testCase.wantUnhandled)
			}
		})
	}
}
