package collecttest

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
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
	answered, answerErr := kea.Call(t.Context(), "known", nil)
	_, unsetErr := kea.Call(t.Context(), "unset", nil)
	_, unknownErr := kea.Call(t.Context(), "unknown", nil)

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

func TestKeaFailsACommandWithTheErrorSetForIt(t *testing.T) {
	// A test that checks a failed command's error is passed on unchanged
	// sets the error and compares it by identity, so Kea returns it as it
	// is, even for a command it also has a reply for.

	// Arrange
	failure := errors.New("refused")
	kea := &Kea{
		Replies: map[string]json.RawMessage{"failing": json.RawMessage(`{}`), "answered": json.RawMessage(`{}`)},
		Errs:    map[string]error{"failing": failure},
	}

	// Act
	failed, failErr := kea.Call(t.Context(), "failing", nil)
	answered, answerErr := kea.Call(t.Context(), "answered", nil)

	// Assert
	if failErr != failure || failed != nil {
		t.Errorf("Call(failing) = %s, %v, want no reply and the set error itself", failed, failErr)
	}
	if answerErr != nil || string(answered) != `{}` {
		t.Errorf("Call(answered) = %s, %v, want its reply", answered, answerErr)
	}
}

func TestADoneContextFailsACallBeforeTheErrorSetForIt(t *testing.T) {
	// A done context fails every call as a real client's would, even a
	// command an error is set for.

	// Arrange
	kea := &Kea{Errs: map[string]error{"failing": errors.New("refused")}}
	done, cancel := context.WithCancel(t.Context())
	cancel()

	// Act
	_, err := kea.Call(done, "failing", nil)

	// Assert
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Call with a done context = %v, want the context's error", err)
	}
}

func TestKeaRecordsWhatEachCallsContextHeld(t *testing.T) {
	// A test of a scrape round reads the record to see whether a command
	// arrived with a deadline, and which, or with its context already done,
	// which then fails the call as a real client does.

	// Arrange
	kea := &Kea{Replies: map[string]json.RawMessage{"command": json.RawMessage(`{}`)}}
	deadline := time.Now().Add(time.Minute)
	withDeadline, cancelDeadline := context.WithDeadline(t.Context(), deadline)
	defer cancelDeadline()
	done, cancel := context.WithCancel(t.Context())
	cancel()

	// Act
	_, _ = kea.Call(withDeadline, "command", nil)
	_, doneErr := kea.Call(done, "command", nil)

	// Assert
	calls := kea.Calls()
	if len(calls) != 2 || !calls[0].Deadline.Equal(deadline) || calls[0].CtxErr != nil ||
		!calls[1].Deadline.IsZero() || !errors.Is(calls[1].CtxErr, context.Canceled) {
		t.Errorf("calls = %+v, want the deadline on the first, and a done context without one on the second", calls)
	}
	if !errors.Is(doneErr, context.Canceled) {
		t.Errorf("Call with a done context = %v, want it to fail with the context's error", doneErr)
	}
}

func TestKeaListsTheCommandOfEachCallInOrder(t *testing.T) {
	// A test reads which commands were sent, and in what order, repeats and
	// failed calls included, without the rest of each call's record.

	// Arrange
	kea := &Kea{Replies: map[string]json.RawMessage{"first": json.RawMessage(`{}`)}}

	// Act
	for _, command := range []string{"first", "second", "first"} {
		_, _ = kea.Call(t.Context(), command, nil)
	}

	// Assert
	if got, want := kea.Commands(), []string{"first", "second", "first"}; !slices.Equal(got, want) {
		t.Errorf("Commands = %q, want %q", got, want)
	}
}

func TestKeaRecordsEachCallsArguments(t *testing.T) {
	// Each call's arguments are recorded as sent, nil for a call without
	// them.

	// Arrange
	kea := &Kea{Replies: map[string]json.RawMessage{"command": json.RawMessage(`{}`)}}
	arguments := json.RawMessage(`{"limit": 2}`)

	// Act
	_, _ = kea.Call(t.Context(), "command", arguments)
	_, _ = kea.Call(t.Context(), "command", nil)

	// Assert
	calls := kea.Calls()
	if len(calls) != 2 || string(calls[0].Arguments) != string(arguments) || calls[1].Arguments != nil {
		t.Errorf("calls = %+v, want the arguments on the first and none on the second", calls)
	}
}
