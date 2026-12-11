package collect_test

import (
	"log/slog"
	"maps"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
)

// Tests for status_service.go: whether the DHCP service is enabled, and what
// holds it disabled.

func TestHealthyCapturesReportAnEnabledService(t *testing.T) {
	// A daemon serving normally is enabled, and every reason is present at 0,
	// so a reason turning on is a series changing, not one appearing.
	for _, name := range statusCaptures {
		t.Run(name, func(t *testing.T) {
			// Arrange
			collector := statusCollectorOf(keatest.Arguments(t, name))

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			if got := promtest.SumOf(families, "kea_dhcp4_service_enabled"); got != 1 {
				t.Errorf("service_enabled = %v, want 1", got)
			}
			want := map[string]float64{"user": 0, "local-command": 0, "remote-command": 0, "db-connection": 0}
			if got := promtest.ValuesByLabel(families, "kea_dhcp4_service_disabled_by", "reason"); !maps.Equal(got, want) {
				t.Errorf("service_disabled_by = %v, want %v", got, want)
			}
		})
	}
}

func TestEachDisableReasonIsReported(t *testing.T) {
	// Whoever is paged for a disabled service needs to know what to undo: a
	// user's command, an HA command from this server or its partner, or a
	// lost database connection each have their own fix. Kea writes the
	// origins in its lists as numbers: 1000 up for a local HA command, 2000
	// up for a remote one, 3000 up for a database connection.
	tests := []struct {
		reason string
		key    string
		value  any
	}{
		{"user", "disabled-by-user", true},
		{"local-command", "disabled-by-local-command", []any{1001}},
		{"remote-command", "disabled-by-remote-command", []any{2001}},
		{"db-connection", "disabled-by-db-connection", []any{3003}},
	}
	for _, testCase := range tests {
		t.Run(testCase.reason, func(t *testing.T) {
			// Arrange
			collector := statusCollectorOf(derivedStatus(t, func(arguments map[string]any) {
				state := statusObjectAt(t, arguments, "dhcp-state")
				state["globally-disabled"] = true
				state[testCase.key] = testCase.value
			}))

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			if got := promtest.SumOf(families, "kea_dhcp4_service_enabled"); got != 0 {
				t.Errorf("service_enabled = %v, want 0", got)
			}
			reasons := promtest.ValuesByLabel(families, "kea_dhcp4_service_disabled_by", "reason")
			if reasons[testCase.reason] != 1 || promtest.SumOf(families, "kea_dhcp4_service_disabled_by") != 1 {
				t.Errorf("service_disabled_by = %v, want only %s at 1", reasons, testCase.reason)
			}
		})
	}
}

func TestAMalformedPartOfTheServiceStateCostsOnlyItsSeries(t *testing.T) {
	// A part of dhcp-state of the wrong type is left out and counted, under
	// its path within dhcp-state; the rest of dhcp-state is still read. A Kea
	// that changes one key then costs only that key's series, and the log
	// names the key itself rather than all of dhcp-state.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	collector := statusCollectorLoggingTo(logger, derivedStatus(t, func(arguments map[string]any) {
		statusObjectAt(t, arguments, "dhcp-state")["disabled-by-user"] = "no"
	}))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	want := map[string]float64{"local-command": 0, "remote-command": 0, "db-connection": 0}
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_service_disabled_by", "reason"); !maps.Equal(got, want) {
		t.Errorf("service_disabled_by = %v, want %v", got, want)
	}
	if got := promtest.SumOf(families, "kea_dhcp4_service_enabled"); got != 1 {
		t.Errorf("service_enabled = %v, want 1", got)
	}
	if got := promtest.SumOf(families, "kea_exporter_unhandled_status_fields"); got != 1 {
		t.Errorf("unhandled_status_fields = %v, want 1", got)
	}
	logged := collecttest.LoggedUnhandledStatusFields(records)
	if want := []string{"dhcp-state.disabled-by-user"}; !slices.Equal(logged, want) {
		t.Errorf("logged %q, want %q", logged, want)
	}
}

func TestAServiceStateKeaDoesNotReportOrCannotBeReadExportsNothing(t *testing.T) {
	// Absent is left out, not reported as enabled or disabled; a dhcp-state
	// that is not an object is left out too, and counted. Either guess would
	// tell whoever is paged that the service is up or down when Kea said
	// neither.
	tests := []struct {
		name          string
		edit          func(arguments map[string]any)
		wantUnhandled float64
	}{
		{"absent", func(arguments map[string]any) { delete(arguments, "dhcp-state") }, 0},
		{"not an object", func(arguments map[string]any) { arguments["dhcp-state"] = "x" }, 1},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			collector := statusCollectorOf(derivedStatus(t, testCase.edit))

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			enabled := promtest.FamilySize(families, "kea_dhcp4_service_enabled")
			reasons := promtest.FamilySize(families, "kea_dhcp4_service_disabled_by")
			if enabled != 0 || reasons != 0 {
				t.Errorf("%d service_enabled and %d service_disabled_by series, want none", enabled, reasons)
			}
			if got := promtest.SumOf(families, "kea_exporter_unhandled_status_fields"); got != testCase.wantUnhandled {
				t.Errorf("unhandled_status_fields = %v, want %v", got, testCase.wantUnhandled)
			}
		})
	}
}
