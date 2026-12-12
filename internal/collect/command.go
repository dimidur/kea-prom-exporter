package collect

// A control command, and the Caller that sends it to Kea.
//
// One reason to change: how a command reaches Kea.

import (
	"context"
	"encoding/json"
)

// Caller sends one control command to Kea and returns the arguments of its
// reply, bounding each call with a deadline of its own.
type Caller interface {
	Call(ctx context.Context, command string) (json.RawMessage, error)
}

// command is one control command bound to the Caller that sends it to Kea.
// The zero value is not usable.
type command struct {
	caller Caller
	name   string
}

// Name is the control command.
func (c command) Name() string { return c.name }

// Send sends the command through its caller and returns the arguments of
// Kea's reply.
func (c command) Send(ctx context.Context) (json.RawMessage, error) {
	return c.caller.Call(ctx, c.name)
}
