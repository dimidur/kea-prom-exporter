package collecttest

import (
	"encoding/json"
	"errors"
	"testing"
)

// Tests for command.go: a control command whose reply is set in advance.

func TestAStubCommandSendsItsArgumentsOrFailsWithItsError(t *testing.T) {
	// A stub command returns the arguments it was set with; an error
	// set wins.

	// Arrange
	failure := errors.New("refused")
	succeeding := StubCommand{Command: "status-get", Arguments: json.RawMessage(`{}`)}
	failing := StubCommand{Command: "status-get", Arguments: json.RawMessage(`{}`), Err: failure}

	// Act
	arguments, succeedErr := succeeding.Send(t.Context())
	_, failErr := failing.Send(t.Context())

	// Assert
	if succeeding.Name() != "status-get" || succeedErr != nil || string(arguments) != `{}` {
		t.Errorf("succeeding command = %s, %s, %v", succeeding.Name(), arguments, succeedErr)
	}
	if !errors.Is(failErr, failure) {
		t.Errorf("failing command error = %v, want %v", failErr, failure)
	}
}
