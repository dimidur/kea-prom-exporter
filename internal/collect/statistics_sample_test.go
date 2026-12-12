package collect

import (
	"encoding/json"
	"testing"
)

// Tests for statistics_sample.go: reading Kea's encoding of a statistic's
// samples.

func TestNewestSampleReadsTheNewestValueAndRefusesWhatIsNotOne(t *testing.T) {
	// Kea reports each statistic as [value, timestamp] samples, newest first.
	// The newest is the value. Anything that is not a usable sample must be
	// refused rather than read as one. No value at all, as an empty list or a
	// null, stays distinct from an unreadable one: a mapped statistic with no
	// value is simply left out, while one whose value is not a number is
	// counted as drift.
	cases := []struct {
		name     string
		in       string
		want     float64
		wantKind sampleKind
	}{
		{"kea sample shape", `[[42, "2026-08-02 20:04:57.000000"]]`, 42, sampleNumber},
		{"first sample is taken (Kea reports newest first)", `[[7, "2026-08-02 20:04:57.754194"], [3, "2026-08-02 19:00:00.000000"]]`, 7, sampleNumber},
		{"float value", `[[1.5, "2026-08-02 20:04:57.754194"]]`, 1.5, sampleNumber},
		// json.Unmarshal of null into a float64 succeeds and leaves 0, so a
		// null read as a number would be a confident zero.
		{"null value", `[[null, "2026-08-02 20:04:57.754194"]]`, 0, sampleMissing},
		{"string value", `[["text", "2026-08-02 20:04:57.754194"]]`, 0, sampleUnreadable},
		{"empty list", `[]`, 0, sampleMissing},
		// An empty inner sample indexes out of range without the length
		// guard, and the panic fails every scrape that reaches it.
		{"empty inner sample", `[[]]`, 0, sampleUnreadable},
		{"not a list", `{"nope": 1}`, 0, sampleUnreadable},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			raw := json.RawMessage(testCase.in)

			// Act
			got, kind := newestSample(raw)

			// Assert
			if kind != testCase.wantKind || got != testCase.want {
				t.Errorf("newestSample(%s) = (%v, %v), want (%v, %v)", testCase.in, got, kind, testCase.want, testCase.wantKind)
			}
		})
	}
}
