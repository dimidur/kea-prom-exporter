// Package field reads one field of Kea's reply that may be missing or
// malformed, so a field Kea changed costs only its own metrics and is noted,
// never failing the whole reply.
package field

// Reading one field leniently.
//
// One reason to change: how a field that may be missing or malformed is read.

import (
	"bytes"
	"encoding/json"
)

// Noter notes a field the exporter cannot read, under its name.
type Noter interface{ Note(key string) }

// null is how Kea writes a value it leaves out.
var null = []byte("null")

// Read decodes raw, the value of the field called name, as Value. It returns
// true only when the field is present and decodes. Missing or null is how Kea
// leaves a value out, so it is neither read nor noted; a value that does not
// decode is noted to unhandled under name. A field of a fixed shape, such as
// a list of three numbers, is read as a slice and its length checked by the
// caller, since decoding into an array fills a short one with zeros.
func Read[Value any](raw json.RawMessage, name string, unhandled Noter) (Value, bool) {
	var value Value
	if len(raw) == 0 || bytes.Equal(raw, null) {
		return value, false
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		unhandled.Note(name)
		// A failed decode can leave value partly filled.
		var zero Value
		return zero, false
	}
	return value, true
}
