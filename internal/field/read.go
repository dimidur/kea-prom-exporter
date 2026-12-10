// Package field reads one possibly missing or malformed field of a Kea
// reply, noting one that does not decode.
package field

// Reading one field leniently.
//
// One reason to change: how a field that may be missing or malformed is read.

import (
	"bytes"
	"encoding/json"
)

// noter notes a field the exporter cannot read, under its name.
type noter interface{ Note(key string) }

// null is how Kea writes a value it leaves out.
var null = []byte("null")

// Read decodes raw, the value of the field called name, as Value. It returns
// true only when the field is present and decodes. Missing or null is how Kea
// leaves a value out, so it is neither read nor noted; a value that does not
// decode is noted to unhandled under name. Decoding into an array fills a
// short one with zeros, so Read does not check an array Value's length, and a
// null element decodes as its type's zero value, so a caller that must tell
// a null element from a zero reads pointers.
func Read[Value any](raw json.RawMessage, name string, unhandled noter) (Value, bool) {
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
