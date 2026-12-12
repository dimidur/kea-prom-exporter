package collect

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
)

// Tests for command.go: a control command sent through its caller.

func TestACommandIsSentThroughItsCallerUnderItsName(t *testing.T) {
	// A scraper's command reaches Kea under its own name, through the caller
	// it is bound to, and the reply comes back as Kea sent it.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"status-get": json.RawMessage(`{"pid":7}`)}}
	statusGet := command{caller: kea, name: "status-get"}

	// Act
	arguments, err := statusGet.Send(t.Context())

	// Assert
	if statusGet.Name() != "status-get" {
		t.Errorf("Name = %q, want status-get", statusGet.Name())
	}
	if sent := kea.Commands(); !slices.Equal(sent, []string{"status-get"}) || err != nil || string(arguments) != `{"pid":7}` {
		t.Errorf("sent %q and got %s, %v; want status-get sent once and Kea's reply", sent, arguments, err)
	}
}
