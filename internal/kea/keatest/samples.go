package keatest

// Reading the values a statistic-get-all capture reports, for one statistic
// or for all of them.
//
// One reason to change: how a test reads a statistic's value from Kea's
// sample encoding.

import (
	"encoding/json"
	"testing"
)

// NewestValue is the newest sample's value of the statistic key in the
// statistic-get-all capture called capture. A key the capture lacks, an
// empty sample list, a null value or one that is not a number fails the
// test.
func NewestValue(t testing.TB, capture, key string) float64 {
	t.Helper()
	return newestValue(t, Statistics[json.RawMessage](t, capture), capture, key)
}

// NewestValues is the newest sample's value of every statistic in the
// statistic-get-all capture called capture, by key. Anything that is not a
// number there fails the test.
func NewestValues(t testing.TB, capture string) map[string]float64 {
	t.Helper()
	statistics := Statistics[json.RawMessage](t, capture)
	values := make(map[string]float64, len(statistics))
	for key := range statistics {
		values[key] = newestValue(t, statistics, capture, key)
	}
	return values
}

// newestValue is the newest sample's value of the statistic key in
// statistics, read from the capture called capture. Anything that is not a
// number there fails the test.
func newestValue(t testing.TB, statistics map[string]json.RawMessage, capture, key string) float64 {
	t.Helper()
	raw, ok := statistics[key]
	if !ok {
		t.Fatalf("%s has no statistic %s", capture, key)
		return 0
	}
	var samples [][]json.RawMessage
	if err := json.Unmarshal(raw, &samples); err != nil {
		t.Fatalf("%s: %s is not a list of samples: %v", capture, key, err)
		return 0
	}
	if len(samples) == 0 || len(samples[0]) == 0 {
		t.Fatalf("%s: %s has no newest sample", capture, key)
		return 0
	}
	// json.Unmarshal of null into a float64 succeeds and leaves 0, so a null
	// would otherwise read as a confident zero.
	if string(samples[0][0]) == "null" {
		t.Fatalf("%s: %s has a null newest value", capture, key)
		return 0
	}
	var value float64
	if err := json.Unmarshal(samples[0][0], &value); err != nil {
		t.Fatalf("%s: %s has a newest value that is not a number: %v", capture, key, err)
		return 0
	}
	return value
}
