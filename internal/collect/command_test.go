package collect_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
)

// Tests for command.go: a control command sent through its caller.

func TestACommandIsSentThroughItsCallerUnderItsName(t *testing.T) {
	// A scraper's command reaches Kea under its own name, through the caller
	// it is bound to, and the reply comes back as Kea sent it.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"status-get": json.RawMessage(`{"pid":7}`)}}
	command := collect.NewCommand(kea, "status-get")

	// Act
	arguments, err := command.Send(t.Context())

	// Assert
	if command.Name() != "status-get" {
		t.Errorf("Name = %q, want status-get", command.Name())
	}
	var sent []string
	for _, call := range kea.Calls() {
		sent = append(sent, call.Command)
	}
	if !slices.Equal(sent, []string{"status-get"}) || err != nil || string(arguments) != `{"pid":7}` {
		t.Errorf("sent %q and got %s, %v; want status-get sent once and Kea's reply", sent, arguments, err)
	}
}
