package keatest

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
)

// Tests for drift.go: the statistics of a Kea newer than the captured one.

func TestDriftedStatisticsAreTheCaptureWithTheFutureOnesAdded(t *testing.T) {
	// A later Kea keeps what the supported one reports and adds to it, so the
	// drifted reply differs from the capture by exactly FutureStatistics.

	// Arrange
	captured := Statistics[json.RawMessage](t, StatisticGetAll)

	// Act
	var drifted map[string]json.RawMessage
	if err := json.Unmarshal(DriftedStatistics(t), &drifted); err != nil {
		t.Fatalf("decode drifted statistics: %v", err)
	}

	// Assert
	var added []string
	for key := range drifted {
		if _, ok := captured[key]; !ok {
			added = append(added, key)
		}
	}
	if want := slices.Sorted(slices.Values(FutureStatistics)); !slices.Equal(slices.Sorted(slices.Values(added)), want) {
		t.Errorf("added %v, want %v", added, want)
	}
	for key, samples := range captured {
		var want bytes.Buffer
		if err := json.Compact(&want, samples); err != nil {
			t.Fatalf("compact %s: %v", key, err)
		}
		if !bytes.Equal(drifted[key], want.Bytes()) {
			t.Errorf("%s = %s, want it as captured: %s", key, drifted[key], want.Bytes())
		}
	}
}
