package status_test

import (
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
)

// Tests for times.go: when the daemon started and last loaded its
// configuration.

func TestStartAndLoadTimesAreUnixTimestamps(t *testing.T) {
	// Kea reports how long ago, which changes every scrape; the exporter
	// turns that into when, which changes only on a restart or a reload.

	// Arrange
	collector := collectorOf(capture(t))

	// Act
	families := collecttest.Gather(t, collector)

	// Assert
	if got, want := collecttest.SumOf(families, "kea_dhcp4_start_time_seconds"), float64(scrapedAt.Unix()-captureUptime); got != want {
		t.Errorf("start_time_seconds = %v, want %v", got, want)
	}
	if got, want := collecttest.SumOf(families, "kea_dhcp4_config_load_time_seconds"), float64(scrapedAt.Unix()-captureReload); got != want {
		t.Errorf("config_load_time_seconds = %v, want %v", got, want)
	}
}

func TestTimesAreAbsentUntilKeaKnowsThem(t *testing.T) {
	// Kea leaves a time out until it knows it; exporting the scrape time in
	// its place would claim a restart that never happened.
	tests := []struct {
		name string
		edit func(arguments map[string]any)
	}{
		{"left out", func(arguments map[string]any) {
			delete(arguments, "uptime")
			delete(arguments, "reload")
		}},
		{"null", func(arguments map[string]any) {
			arguments["uptime"] = nil
			arguments["reload"] = nil
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			collector := collectorOf(derived(t, testCase.edit))

			// Act
			families := collecttest.Gather(t, collector)

			// Assert
			for _, name := range []string{"kea_dhcp4_start_time_seconds", "kea_dhcp4_config_load_time_seconds"} {
				if got := collecttest.FamilySize(families, name); got != 0 {
					t.Errorf("%d %s series, want none", got, name)
				}
			}
			if got := collecttest.SumOf(families, "kea_exporter_unhandled_status_fields"); got != 0 {
				t.Errorf("unhandled_status_fields = %v, want 0", got)
			}
		})
	}
}

func TestATimeOfTheWrongTypeIsCounted(t *testing.T) {
	// A time Kea changes the type of is left out and counted; the other
	// time is still read.

	// Arrange
	collector := collectorOf(derived(t, func(arguments map[string]any) { arguments["uptime"] = "long" }))

	// Act
	families := collecttest.Gather(t, collector)

	// Assert
	if got := collecttest.FamilySize(families, "kea_dhcp4_start_time_seconds"); got != 0 {
		t.Errorf("%d start_time_seconds series, want none", got)
	}
	if got := collecttest.FamilySize(families, "kea_dhcp4_config_load_time_seconds"); got != 1 {
		t.Errorf("%d config_load_time_seconds series, want 1", got)
	}
	if got := collecttest.SumOf(families, "kea_exporter_unhandled_status_fields"); got != 1 {
		t.Errorf("unhandled_status_fields = %v, want 1", got)
	}
}
