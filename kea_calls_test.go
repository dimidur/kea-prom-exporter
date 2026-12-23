//go:build compat

package main

// Sending the Kea under test a command and reading its reply, for the
// compatibility check's own calls beside the exporter's.

import (
	"encoding/json"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea"
)

// callKea sends command with arguments, nil for none, through client and
// returns the reply's arguments; a failed call fails t.
func callKea(t *testing.T, client *kea.Client, command string, arguments any) json.RawMessage {
	t.Helper()
	reply, err := callKeaErr(t, client, command, arguments)
	if err != nil {
		t.Fatalf("%s: %v", command, err)
	}
	return reply
}

// callKeaErr sends command with arguments, nil for none, through client and
// returns the reply's arguments and the call's error; arguments that do not
// encode fail t.
func callKeaErr(t *testing.T, client *kea.Client, command string, arguments any) (json.RawMessage, error) {
	t.Helper()
	var encoded json.RawMessage
	if arguments != nil {
		var err error
		if encoded, err = json.Marshal(arguments); err != nil {
			t.Fatalf("encode the arguments of %s: %v", command, err)
		}
	}
	return client.Call(t.Context(), command, encoded)
}

// decodeInto decodes arguments, the arguments of command's reply, into a
// value of T; arguments that do not decode fail t.
func decodeInto[T any](t *testing.T, command string, arguments json.RawMessage) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(arguments, &value); err != nil {
		t.Fatalf("decode the reply to %s: %v", command, err)
	}
	return value
}
