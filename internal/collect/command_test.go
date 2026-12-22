package collect

import (
	"encoding/json"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
)

// Tests for command.go: a control command sent through its caller.

func TestACommandIsSentThroughItsCallerUnderItsNameWithoutArguments(t *testing.T) {
	// A scraper's command reaches Kea under its own name and without
	// arguments, through the caller it is bound to, and the reply comes back
	// as Kea sent it.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"status-get": json.RawMessage(`{"pid":7}`)}}
	statusGet := command{caller: kea, name: "status-get"}

	// Act
	arguments, err := statusGet.Send(t.Context())

	// Assert
	if statusGet.Name() != "status-get" {
		t.Errorf("Name = %q, want status-get", statusGet.Name())
	}
	calls := kea.Calls()
	if len(calls) != 1 || calls[0].Command != "status-get" || calls[0].Arguments != nil || err != nil || string(arguments) != `{"pid":7}` {
		t.Errorf("calls %+v and got %s, %v; want status-get sent once without arguments and Kea's reply", calls, arguments, err)
	}
}
