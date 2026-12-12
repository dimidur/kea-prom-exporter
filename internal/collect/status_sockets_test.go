package collect

import (
	"maps"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
)

// Tests for status_sockets.go: the state of the daemon's DHCP sockets.

func TestHealthyCapturesReportReadySockets(t *testing.T) {
	// Every status-get capture is of a daemon listening normally: ready,
	// with no errors, and every other known state present at 0.
	for _, name := range statusCaptures {
		t.Run(name, func(t *testing.T) {
			// Arrange
			collector := statusCollectorOf(keatest.Arguments(t, name))

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			want := map[string]float64{"ready": 1, "retrying": 0, "failed": 0}
			if got := promtest.ValuesByLabel(families, "kea_dhcp4_sockets_state", "state"); !maps.Equal(got, want) {
				t.Errorf("sockets_state = %v, want %v", got, want)
			}
			if got := promtest.FamilySize(families, "kea_dhcp4_sockets_errors"); got != 1 {
				t.Errorf("%d sockets_errors series, want 1", got)
			}
			if got := promtest.SumOf(families, "kea_dhcp4_sockets_errors"); got != 0 {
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
			collector := statusCollectorOf(derivedStatus(t, func(arguments map[string]any) {
				sockets := statusObjectAt(t, arguments, "sockets")
				sockets["status"] = testCase.state
				sockets["errors"] = testCase.errors
			}))

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			states := promtest.ValuesByLabel(families, "kea_dhcp4_sockets_state", "state")
			if states[testCase.state] != 1 || promtest.SumOf(families, "kea_dhcp4_sockets_state") != 1 {
				t.Errorf("sockets_state = %v, want only %s at 1", states, testCase.state)
			}
			if got := promtest.SumOf(families, "kea_dhcp4_sockets_errors"); got != testCase.wantErrors {
				t.Errorf("sockets_errors = %v, want %v", got, testCase.wantErrors)
			}
		})
	}
}

func TestAnUnknownSocketStateIsAnExtraSeries(t *testing.T) {
	// A socket state a later Kea adds is exported beside the known ones and
	// noted as unhandled, so it shows up rather than vanishing.

	// Arrange
	unhandled := &collecttest.KeyRecorder{}
	collector := statusCollectorCountingIn(unhandled, derivedStatus(t, func(arguments map[string]any) {
		statusObjectAt(t, arguments, "sockets")["status"] = "draining"
	}))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	want := map[string]float64{"ready": 0, "retrying": 0, "failed": 0, "draining": 1}
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_sockets_state", "state"); !maps.Equal(got, want) {
		t.Errorf("sockets_state = %v, want %v", got, want)
	}
	if want := []string{"sockets.status=draining"}; !slices.Equal(unhandled.Keys, want) {
		t.Errorf("noted %q, want %q", unhandled.Keys, want)
	}
}

func TestUnreadableSocketsCostOnlyTheSeriesTheyFeed(t *testing.T) {
	// Absent sockets are left out, not reported as a state; sockets of the
	// wrong shape, or a malformed part of them, cost only the series they
	// feed, and are noted as unhandled. A null error list, which Kea never
	// sends, reads as no list: 0, and nothing noted.
	tests := []struct {
		name          string
		edit          func(t testing.TB, arguments map[string]any)
		wantStates    int
		wantErrors    int
		wantUnhandled []string
	}{
		{"absent", func(_ testing.TB, arguments map[string]any) { delete(arguments, "sockets") }, 0, 0, nil},
		{"not an object", func(_ testing.TB, arguments map[string]any) { arguments["sockets"] = "x" }, 0, 0, []string{"sockets"}},
		{"a status of the wrong type", func(t testing.TB, arguments map[string]any) {
			statusObjectAt(t, arguments, "sockets")["status"] = 1
		}, 0, 1, []string{"sockets.status"}},
		{"errors of the wrong type", func(t testing.TB, arguments map[string]any) {
			sockets := statusObjectAt(t, arguments, "sockets")
			sockets["status"] = "failed"
			sockets["errors"] = "x"
		}, 3, 0, []string{"sockets.errors"}},
		{"null errors", func(t testing.TB, arguments map[string]any) {
			statusObjectAt(t, arguments, "sockets")["errors"] = nil
		}, 3, 1, nil},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			unhandled := &collecttest.KeyRecorder{}
			collector := statusCollectorCountingIn(unhandled, derivedStatus(t, func(arguments map[string]any) { testCase.edit(t, arguments) }))

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			if got := promtest.FamilySize(families, "kea_dhcp4_sockets_state"); got != testCase.wantStates {
				t.Errorf("%d sockets_state series, want %d", got, testCase.wantStates)
			}
			if got := promtest.FamilySize(families, "kea_dhcp4_sockets_errors"); got != testCase.wantErrors {
				t.Errorf("%d sockets_errors series, want %d", got, testCase.wantErrors)
			}
			if !slices.Equal(unhandled.Keys, testCase.wantUnhandled) {
				t.Errorf("noted %q, want %q", unhandled.Keys, testCase.wantUnhandled)
			}
		})
	}
}
