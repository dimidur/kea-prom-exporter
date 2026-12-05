package keatest

// Payloads a live Kea would send but no capture holds, derived from a
// capture by an edit, as CONTRIBUTING allows under "Tests without a Kea
// instance".
//
// One reason to change: how a test builds a payload from a capture.

import (
	"bytes"
	"encoding/json"
	"testing"
)

// DerivedArguments is the arguments of the capture called name, edited by
// edit. Numbers keep their captured text, so what the edit leaves alone is
// as Kea sent it.
func DerivedArguments(t testing.TB, name string, edit func(arguments map[string]any)) json.RawMessage {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(Arguments(t, name)))
	decoder.UseNumber()
	var arguments map[string]any
	if err := decoder.Decode(&arguments); err != nil {
		t.Fatalf("decode the arguments of %s: %v", name, err)
		return nil
	}
	edit(arguments)
	derived, err := json.Marshal(arguments)
	if err != nil {
		t.Fatalf("encode the arguments derived from %s: %v", name, err)
		return nil
	}
	return derived
}
