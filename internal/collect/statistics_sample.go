package collect

// Kea's encoding of a statistic's samples.
//
// One reason to change: how Kea encodes a statistic's value.

import (
	"bytes"
	"encoding/json"
)

// sampleKind is what the newest sample of a statistic holds.
type sampleKind int

const (
	// Not Kea's sample shape, or a value that is not a number.
	sampleUnreadable sampleKind = iota
	sampleNumber
	sampleMissing // no value: an empty sample list, or a null
)

// newestSample reads the newest sample from Kea's `[[value, ts], ...]` shape,
// and says what it holds; the value is meaningful only for sampleNumber. Kea
// reports samples newest-first, so the newest is index 0.
func newestSample(raw json.RawMessage) (float64, sampleKind) {
	var samples [][]json.RawMessage
	if err := json.Unmarshal(raw, &samples); err != nil {
		return 0, sampleUnreadable
	}
	// An empty list or a null is no value: docs/explanation/metrics.md,
	// "Statistics the exporter cannot export".
	if len(samples) == 0 {
		return 0, sampleMissing
	}
	if len(samples[0]) == 0 {
		return 0, sampleUnreadable
	}
	// json.Unmarshal of null into a float64 succeeds and leaves 0, so a null
	// from anything but Kea would otherwise read as a confident zero.
	if bytes.Equal(samples[0][0], jsonNull) {
		return 0, sampleMissing
	}
	var value float64
	if err := json.Unmarshal(samples[0][0], &value); err != nil {
		return 0, sampleUnreadable
	}
	return value, sampleNumber
}
