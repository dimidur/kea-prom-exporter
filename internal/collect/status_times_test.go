package collect

import (
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
)

// Tests for status_times.go: when the daemon started and last loaded its
// configuration.

func TestStartAndLoadTimesAreUnixTimestamps(t *testing.T) {
	// Kea reports how long ago, which changes every scrape; the exporter
	// turns that into when, which changes only on a restart or a reload.

	// Arrange
	collector := statusCollectorOf(statusCapture(t))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got, want := promtest.SumOf(families, "kea_dhcp4_start_time_seconds"), float64(statusScrapedAt.Unix()-statusCaptureUptime); got != want {
		t.Errorf("start_time_seconds = %v, want %v", got, want)
	}
	if got, want := promtest.SumOf(families, "kea_dhcp4_config_load_time_seconds"), float64(statusScrapedAt.Unix()-statusCaptureReload); got != want {
		t.Errorf("config_load_time_seconds = %v, want %v", got, want)
	}
}

func TestTimesAreAbsentUntilKeaKnowsThem(t *testing.T) {
	// Kea leaves a time out until it knows it; exporting the scrape time in
	// its place would claim a restart that never happened.

	// Arrange
	unhandled := &collecttest.KeyRecorder{}
	collector := statusCollectorCountingIn(unhandled, derivedStatus(t, func(arguments map[string]any) {
		delete(arguments, "uptime")
		delete(arguments, "reload")
	}))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	for _, name := range []string{"kea_dhcp4_start_time_seconds", "kea_dhcp4_config_load_time_seconds"} {
		if got := promtest.FamilySize(families, name); got != 0 {
			t.Errorf("%d %s series, want none", got, name)
		}
	}
	if len(unhandled.Keys) != 0 {
		t.Errorf("noted %q, want nothing", unhandled.Keys)
	}
}

func TestATimeOfTheWrongTypeIsNoted(t *testing.T) {
	// A time Kea changes the type of is left out and noted; the other time
	// is still read.

	// Arrange
	unhandled := &collecttest.KeyRecorder{}
	collector := statusCollectorCountingIn(unhandled, derivedStatus(t, func(arguments map[string]any) { arguments["uptime"] = "long" }))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.FamilySize(families, "kea_dhcp4_start_time_seconds"); got != 0 {
		t.Errorf("%d start_time_seconds series, want none", got)
	}
	if got := promtest.FamilySize(families, "kea_dhcp4_config_load_time_seconds"); got != 1 {
		t.Errorf("%d config_load_time_seconds series, want 1", got)
	}
	if want := []string{"uptime"}; !slices.Equal(unhandled.Keys, want) {
		t.Errorf("noted %q, want %q", unhandled.Keys, want)
	}
}
