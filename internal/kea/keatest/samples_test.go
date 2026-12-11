package keatest

import (
	"encoding/json"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/tbtest"
)

// Tests for samples.go: reading the value a capture reports for one
// statistic.

func TestNewestValueIsTheNewestSampleOfACapturedStatistic(t *testing.T) {
	// The value is the newest sample's, as Kea reports it, read from the
	// capture itself: the primary sent 94450 packets when it was captured.

	// Arrange
	const key = "pkt4-sent"

	// Act
	got := NewestValue(t, StatisticGetAll, key)

	// Assert
	if got != 94450 {
		t.Errorf("NewestValue(%s, %s) = %v, want 94450", StatisticGetAll, key, got)
	}
}

func TestNewestValueFailsTheTestOnAnythingButANumber(t *testing.T) {
	// A test reading a value it cannot have would otherwise go on with 0 and
	// pass vacuously: a null in particular decodes into a float64 as 0.
	cases := map[string]string{
		"empty sample list":   `[]`,
		"empty newest sample": `[[]]`,
		"null value":          `[[null, "2026-08-02 20:04:57.754194"]]`,
		"string value":        `[["text", "2026-08-02 20:04:57.754194"]]`,
		"not a list":          `{"nope": 1}`,
		"null sample list":    `null`,
	}
	for name, samples := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			const key = "pkt4-sent"
			statistics := map[string]json.RawMessage{key: json.RawMessage(samples)}
			recorder := &tbtest.Recording{TB: t}

			// Act
			got := newestValue(recorder, statistics, "test.json", key)

			// Assert
			if len(recorder.Failures) != 1 || got != 0 {
				t.Errorf("newestValue(%s) = %v with failures %q, want 0 and one failure", samples, got, recorder.Failures)
			}
		})
	}
}

func TestNewestValueFailsTheTestOnAStatisticTheCaptureLacks(t *testing.T) {
	// A statistic missing from the capture has no value to read, so it is a
	// failed test rather than a 0.

	// Arrange
	statistics := map[string]json.RawMessage{"pkt4-received": json.RawMessage(`[[1, "2026-08-02 20:04:57.754194"]]`)}
	recorder := &tbtest.Recording{TB: t}

	// Act
	got := newestValue(recorder, statistics, "test.json", "pkt4-sent")

	// Assert
	if len(recorder.Failures) != 1 || got != 0 {
		t.Errorf("newestValue of a missing statistic = %v with failures %q, want 0 and one failure", got, recorder.Failures)
	}
}
