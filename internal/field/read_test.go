package field_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/field"
)

// Tests for read.go: reading one field of Kea's reply that may be missing or
// malformed.

// keyRecorder is a noter that records each key noted, in order.
type keyRecorder []string

// Note records key.
func (r *keyRecorder) Note(key string) { *r = append(*r, key) }

func TestAFieldIsReadOnlyWhenPresentAndOnlyMalformedIsNoted(t *testing.T) {
	// Missing and null are how Kea leaves a value out, so neither is read
	// nor noted; a value of the wrong type is Kea drift, so it is not read
	// and is noted under the field's name; a value of the right type is
	// read.
	tests := []struct {
		name      string
		raw       json.RawMessage
		wantValue float64
		wantRead  bool
		wantNoted []string
	}{
		{"missing", nil, 0, false, nil},
		{"null", json.RawMessage(`null`), 0, false, nil},
		{"present", json.RawMessage(`5`), 5, true, nil},
		{"of the wrong type", json.RawMessage(`"5"`), 0, false, []string{"uptime"}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			var notes keyRecorder

			// Act
			value, read := field.Read[float64](testCase.raw, "uptime", &notes)

			// Assert
			if value != testCase.wantValue || read != testCase.wantRead {
				t.Errorf("Read = %v, %v, want %v, %v", value, read, testCase.wantValue, testCase.wantRead)
			}
			if !slices.Equal(notes, testCase.wantNoted) {
				t.Errorf("noted %q, want %q", notes, testCase.wantNoted)
			}
		})
	}
}
