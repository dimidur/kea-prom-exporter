package keatest

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/tbtest"
)

// Tests for derived.go: a capture's arguments, edited.

func TestDerivedArgumentsAreTheCaptureEdited(t *testing.T) {
	// A derived payload is the capture with exactly the edit applied:
	// what the edit leaves alone keeps its captured text, numbers included.

	// Arrange
	edit := func(arguments map[string]any) {
		delete(arguments, "high-availability")
		arguments["sockets"] = map[string]any{"status": "failed", "errors": []string{"a"}}
	}

	// Act
	derived := DerivedArguments(t, StatusGet, edit)

	// Assert
	var got, captured map[string]json.RawMessage
	if err := json.Unmarshal(derived, &got); err != nil {
		t.Fatalf("decode the derived arguments: %v", err)
	}
	if err := json.Unmarshal(Arguments(t, StatusGet), &captured); err != nil {
		t.Fatalf("decode the captured arguments: %v", err)
	}
	if _, ok := got["high-availability"]; ok {
		t.Error("the deleted key is still there")
	}
	if string(got["sockets"]) != `{"errors":["a"],"status":"failed"}` {
		t.Errorf("sockets = %s, want the edited value", got["sockets"])
	}
	// Kea writes these averages as 1.0, a text a float64 would re-encode
	// as 1.
	var queue bytes.Buffer
	if err := json.Compact(&queue, captured["packet-queue-statistics"]); err != nil {
		t.Fatalf("compact the captured queue statistics: %v", err)
	}
	if string(got["packet-queue-statistics"]) != queue.String() {
		t.Errorf("packet-queue-statistics = %s, want the captured %s", got["packet-queue-statistics"], queue.String())
	}
}

func TestDerivedArgumentsFailTheTestOnWhatTheyCannotBuild(t *testing.T) {
	// A capture that is not there, or an edit that cannot be encoded, is a
	// failed test rather than an empty payload.
	cases := map[string]func(testing.TB){
		"an unknown capture": func(tb testing.TB) {
			DerivedArguments(tb, "no-such-capture.json", func(map[string]any) {})
		},
		"an edit that cannot be encoded": func(tb testing.TB) {
			DerivedArguments(tb, StatusGet, func(arguments map[string]any) { arguments["x"] = make(chan int) })
		},
	}
	for name, derive := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			recorder := &tbtest.Recording{TB: t}

			// Act
			derive(recorder)

			// Assert
			if len(recorder.Failures) == 0 {
				t.Error("DerivedArguments did not fail the test")
			}
		})
	}
}
