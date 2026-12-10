package collect_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
)

// Tests for command.go: decoding the reply of a command sent through a
// Command.

func TestAReplyArrivesDecodedAsTheTypeAsked(t *testing.T) {
	// A reply read through Send arrives decoded as the type Send is given.

	// Arrange
	command := collecttest.StubCommand{Command: "status-get", Arguments: json.RawMessage(`{"pid":7}`)}

	// Act
	got, err := collect.Send[struct{ PID int }](t.Context(), command)

	// Assert
	if err != nil || got.PID != 7 {
		t.Errorf("Send = %+v, %v, want pid 7", got, err)
	}
}

func TestAFailedCommandIsReportedAsItIs(t *testing.T) {
	// The round logs a failed command's error beside the command's name, so
	// wrapping it here would repeat the name in every failed-command line.

	// Arrange
	failure := errors.New(`kea call "status-get": refused`)
	command := collecttest.StubCommand{Command: "status-get", Err: failure}

	// Act
	_, err := collect.Send[struct{}](t.Context(), command)

	// Assert
	if err != failure {
		t.Errorf("err = %v, want the command's own error unchanged", err)
	}
}

func TestAReplyThatDoesNotDecodeNamesItsCommand(t *testing.T) {
	// A reply whose arguments are not the shape asked for is Kea drift in
	// that command, so the error has to say which command, and keep the
	// decoder's reason.

	// Arrange
	command := collecttest.StubCommand{Command: "status-get", Arguments: json.RawMessage(`{"pid":"seven"}`)}

	// Act
	_, err := collect.Send[struct{ PID int }](t.Context(), command)

	// Assert
	var typeErr *json.UnmarshalTypeError
	if err == nil || !strings.Contains(err.Error(), "decode status-get arguments") || !errors.As(err, &typeErr) {
		t.Errorf("err = %v, want it to name status-get and wrap the decode error", err)
	}
}
