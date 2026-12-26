package collect

import (
	"encoding/json"
	"slices"
	"testing"
)

// Tests for statistics_unreported.go: which per-subnet statistics Kea has
// not yet reported for a configured subnet, and so are exported at 0.

func TestTheFailureKeysKeaLeavesOutForAConfiguredSubnetAreZeroed(t *testing.T) {
	// Kea reports a subnet's allocation failures only from its first
	// failure, so a healthy server would have no series for them and an
	// alert could not tell "no failures" from "exporter broken"
	// (docs/explanation/metrics.md, "Per-subnet allocation failures start at
	// 0").
	// Only a key Kea leaves out is zeroed, so Kea's own value, or its
	// having no value, always wins; and only for a configured subnet, so a
	// removed subnet gets no new series.
	everyKey := func(id string) []string {
		return []string{
			"subnet[" + id + "].v4-allocation-fail",
			"subnet[" + id + "].v4-allocation-fail-no-pools",
			"subnet[" + id + "].v4-allocation-fail-shared-network",
			"subnet[" + id + "].v4-allocation-fail-subnet",
		}
	}
	tests := []struct {
		name       string
		stats      string
		configured []string
		want       []string
	}{
		{"no failure reported, for each configured subnet",
			`{"subnet[2].total-addresses":[[11,"2026-12-25 10:00:00.000000"]],
			  "subnet[1].total-addresses":[[11,"2026-12-25 10:00:00.000000"]]}`,
			[]string{"2", "1"}, append(everyKey("1"), everyKey("2")...)},
		{"a failure Kea reports, with a value",
			`{"subnet[1].v4-allocation-fail":[[3,"2026-12-25 10:00:00.000000"]]}`,
			[]string{"1"}, everyKey("1")[1:]},
		{"a failure Kea reports with no value",
			`{"subnet[1].v4-allocation-fail-no-pools":[],"subnet[1].v4-allocation-fail-subnet":[[null,"2026-12-25 10:00:00.000000"]]}`,
			[]string{"1"}, []string{"subnet[1].v4-allocation-fail", "subnet[1].v4-allocation-fail-shared-network"}},
		{"a removed subnet's failures",
			`{"subnet[3].v4-allocation-fail":[[3,"2026-12-25 10:00:00.000000"]]}`,
			[]string{"1"}, everyKey("1")},
		{"no subnet configured",
			`{"v4-allocation-fail":[[0,"2026-12-25 10:00:00.000000"]]}`,
			nil, nil},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			var stats map[string]json.RawMessage
			if err := json.Unmarshal([]byte(testCase.stats), &stats); err != nil {
				t.Fatalf("decode the statistics: %v", err)
			}
			configured := map[string]struct{}{}
			for _, id := range testCase.configured {
				configured[id] = struct{}{}
			}

			// Act
			got := unreportedZeros(stats, configured)

			// Assert: as sets, since the keys come in no order.
			if got = slices.Sorted(slices.Values(got)); !slices.Equal(got, testCase.want) {
				t.Errorf("unreportedZeros = %q, want %q", got, testCase.want)
			}
		})
	}
}
