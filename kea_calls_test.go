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

// sample is the newest value of one of Kea's statistics and when Kea set
// it.
type sample struct {
	value float64
	at    string
}

// statistics returns the newest sample of each of Kea's statistics whose
// newest sample is a number and a time, read through client with
// statistic-get-all. The values are decoded here rather than by the
// exporter's statistics mapping, so an exporter bug cannot look like Kea's.
// A statistic of any other shape is left out, not failed: the exporter
// tolerates one, and the check that every statistic is known reports a new
// one.
func statistics(t *testing.T, client *kea.Client) map[string]sample {
	t.Helper()
	reply := decodeInto[map[string][][]any](t, "statistic-get-all", callKea(t, client, "statistic-get-all", nil))
	samples := make(map[string]sample, len(reply))
	for name, history := range reply {
		if len(history) == 0 || len(history[0]) < 2 {
			continue
		}
		value, isNumber := history[0][0].(float64)
		at, isTime := history[0][1].(string)
		if isNumber && isTime {
			samples[name] = sample{value: value, at: at}
		}
	}
	return samples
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
