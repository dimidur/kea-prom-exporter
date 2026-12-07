package collecttest

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// Tests for kea.go: the Kea that answers from a table.

func TestKeaAnswersEachCommandFromItsTable(t *testing.T) {
	// A test sets what Kea answers per command; a command it did not set
	// fails the way a Kea with no such command fails a scrape.

	// Arrange
	var seen []string
	kea := &Kea{
		Replies: map[string]json.RawMessage{"known": json.RawMessage(`{"pid":1}`), "unset": nil},
		OnCall:  func(command string) { seen = append(seen, command) },
	}

	// Act
	answered, answerErr := kea.Call(t.Context(), "known")
	_, unsetErr := kea.Call(t.Context(), "unset")
	_, unknownErr := kea.Call(t.Context(), "unknown")

	// Assert
	if answerErr != nil || string(answered) != `{"pid":1}` {
		t.Errorf("Call(known) = %s, %v, want its reply", answered, answerErr)
	}
	for name, err := range map[string]error{"unset": unsetErr, "unknown": unknownErr} {
		if err == nil || err.Error() != noReply(name).Error() {
			t.Errorf("Call(%s) error = %v, want %v", name, err, noReply(name))
		}
	}
	if len(seen) != 3 {
		t.Errorf("OnCall saw %v, want each of the 3 calls", seen)
	}
}

func TestKeaRecordsWhatEachCallsContextHeld(t *testing.T) {
	// A test of the collector reads the record to see whether a command
	// arrived with a deadline, or with its context already done, which then
	// fails the call as a real client does.

	// Arrange
	kea := &Kea{Replies: map[string]json.RawMessage{"command": json.RawMessage(`{}`)}}
	withDeadline, cancelDeadline := context.WithTimeout(t.Context(), time.Minute)
	defer cancelDeadline()
	done, cancel := context.WithCancel(t.Context())
	cancel()

	// Act
	_, _ = kea.Call(withDeadline, "command")
	_, doneErr := kea.Call(done, "command")

	// Assert
	calls := kea.Calls()
	if len(calls) != 2 || !calls[0].HadDeadline || calls[0].CtxErr != nil || !errors.Is(calls[1].CtxErr, context.Canceled) {
		t.Errorf("calls = %+v, want a deadline on the first and a done context on the second", calls)
	}
	if !errors.Is(doneErr, context.Canceled) {
		t.Errorf("Call with a done context = %v, want it to fail with the context's error", doneErr)
	}
}
