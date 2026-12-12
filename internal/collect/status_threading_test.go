package collect

import (
	"maps"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
)

// Tests for status_threading.go: multi-threading, the thread pool and the
// packet queue.

func TestMultiThreadingFieldsAreReported(t *testing.T) {
	// The primary capture runs multi-threaded: its pool, its queue's
	// capacity and the queue's average length over each window Kea keeps.

	// Arrange
	collector := statusCollectorOf(statusCapture(t))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	want := map[string]float64{
		"kea_dhcp4_multi_threading_enabled": 1,
		"kea_dhcp4_thread_pool_size":        4,
		"kea_dhcp4_packet_queue_capacity":   28,
	}
	for name, value := range want {
		if got := promtest.SumOf(families, name); got != value || promtest.FamilySize(families, name) != 1 {
			t.Errorf("%s = %v in %d series, want %v in 1", name, got, promtest.FamilySize(families, name), value)
		}
	}
	windows := map[string]float64{"10": 1, "100": 1, "1000": 1}
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_packet_queue_length_average", "window"); !maps.Equal(got, windows) {
		t.Errorf("packet_queue_length_average = %v, want %v", got, windows)
	}
}

func TestEachQueueAverageIsLabelledWithItsWindow(t *testing.T) {
	// Kea lists the averages in a fixed order of windows, 10, 100 and 1000
	// packets, so each is labelled by its place. The compatibility Kea's
	// capture has a different average in each window, which a swap shows.

	// Arrange
	collector := statusCollectorOf(keatest.Arguments(t, keatest.StatusGetNoHA))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	want := map[string]float64{"10": 0.0951626, "100": 0.00995017, "1000": 0.0009995}
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_packet_queue_length_average", "window"); !maps.Equal(got, want) {
		t.Errorf("packet_queue_length_average = %v, want %v", got, want)
	}
}

func TestMultiThreadingOffLeavesOutItsFields(t *testing.T) {
	// A single-threaded daemon has no pool or queue, and Kea says so by
	// leaving their fields out: absent, not 0, which would read as a pool of
	// no threads.

	// Arrange
	unhandled := &collecttest.KeyRecorder{}
	collector := statusCollectorCountingIn(unhandled, derivedStatus(t, func(arguments map[string]any) {
		arguments["multi-threading-enabled"] = false
		delete(arguments, "thread-pool-size")
		delete(arguments, "packet-queue-size")
		delete(arguments, "packet-queue-statistics")
	}))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.SumOf(families, "kea_dhcp4_multi_threading_enabled"); got != 0 || promtest.FamilySize(families, "kea_dhcp4_multi_threading_enabled") != 1 {
		t.Errorf("multi_threading_enabled = %v, want 0 in one series", got)
	}
	for _, name := range []string{"kea_dhcp4_thread_pool_size", "kea_dhcp4_packet_queue_capacity", "kea_dhcp4_packet_queue_length_average"} {
		if got := promtest.FamilySize(families, name); got != 0 {
			t.Errorf("%d %s series, want none", got, name)
		}
	}
	if len(unhandled.Keys) != 0 {
		t.Errorf("noted %q, want nothing", unhandled.Keys)
	}
}

func TestANullQueueAverageLeavesOutOnlyItsWindow(t *testing.T) {
	// Kea writes every average as a number; a null one, which it never sends,
	// is defended against as a field left out: its window has no series
	// rather than a confident 0, the others are still exported, and nothing
	// is noted.

	// Arrange
	unhandled := &collecttest.KeyRecorder{}
	collector := statusCollectorCountingIn(unhandled, derivedStatus(t, func(arguments map[string]any) {
		arguments["packet-queue-statistics"] = []any{1.5, nil, 3.5}
	}))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	want := map[string]float64{"10": 1.5, "1000": 3.5}
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_packet_queue_length_average", "window"); !maps.Equal(got, want) {
		t.Errorf("packet_queue_length_average = %v, want %v", got, want)
	}
	if len(unhandled.Keys) != 0 {
		t.Errorf("noted %q, want nothing", unhandled.Keys)
	}
}

func TestAQueueStatisticOfTheWrongShapeIsNoted(t *testing.T) {
	// Kea sends one average per window, three in all. A list of another
	// length, or of something other than numbers, cannot be matched to the
	// windows, so it costs the window series and is noted; the rest of the
	// reply, the HA metrics included, is still read.
	tests := []struct {
		name  string
		value any
	}{
		{"two averages", []any{1.0, 2.0}},
		{"four averages", []any{1.0, 2.0, 3.0, 4.0}},
		{"not numbers", []any{"a", "b", "c"}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			unhandled := &collecttest.KeyRecorder{}
			collector := statusCollectorCountingIn(unhandled, derivedStatus(t, func(arguments map[string]any) {
				arguments["packet-queue-statistics"] = testCase.value
			}))

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			if got := promtest.FamilySize(families, "kea_dhcp4_packet_queue_length_average"); got != 0 {
				t.Errorf("%d packet_queue_length_average series, want none", got)
			}
			if want := []string{"packet-queue-statistics"}; !slices.Equal(unhandled.Keys, want) {
				t.Errorf("noted %q, want %q", unhandled.Keys, want)
			}
			if got := promtest.SumOf(families, "kea_dhcp4_ha_enabled"); got != 1 {
				t.Errorf("ha_enabled = %v, want the capture's 1", got)
			}
		})
	}
}

func TestAThreadingFieldOfTheWrongTypeCostsOnlyItself(t *testing.T) {
	// Each threading field is read on its own, so one Kea changes the type
	// of leaves the others exported.
	tests := []struct {
		key    string
		family string
	}{
		{"multi-threading-enabled", "kea_dhcp4_multi_threading_enabled"},
		{"thread-pool-size", "kea_dhcp4_thread_pool_size"},
		{"packet-queue-size", "kea_dhcp4_packet_queue_capacity"},
	}
	for _, testCase := range tests {
		t.Run(testCase.key, func(t *testing.T) {
			// Arrange
			unhandled := &collecttest.KeyRecorder{}
			collector := statusCollectorCountingIn(unhandled, derivedStatus(t, func(arguments map[string]any) { arguments[testCase.key] = "x" }))

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			series := map[string]int{
				"kea_dhcp4_multi_threading_enabled":     1,
				"kea_dhcp4_thread_pool_size":            1,
				"kea_dhcp4_packet_queue_capacity":       1,
				"kea_dhcp4_packet_queue_length_average": 3,
			}
			series[testCase.family] = 0
			for family, want := range series {
				if got := promtest.FamilySize(families, family); got != want {
					t.Errorf("%d %s series, want %d", got, family, want)
				}
			}
			if want := []string{testCase.key}; !slices.Equal(unhandled.Keys, want) {
				t.Errorf("noted %q, want %q", unhandled.Keys, want)
			}
		})
	}
}
