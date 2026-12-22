package collect

// A control command, and the Caller that sends it to Kea.
//
// One reason to change: how a command reaches Kea.

import (
	"context"
	"encoding/json"
)

// Caller sends one control command to Kea with its arguments, none when they
// are nil, under ctx, and returns the arguments of Kea's reply.
type Caller interface {
	Call(ctx context.Context, command string, arguments json.RawMessage) (json.RawMessage, error)
}

// command is one control command bound to the Caller that sends it to Kea.
// The zero value is not usable.
type command struct {
	caller Caller
	name   string
}

// Name is the control command.
func (c command) Name() string { return c.name }

// Send sends the command, without arguments, through its caller and returns
// the arguments of Kea's reply.
func (c command) Send(ctx context.Context) (json.RawMessage, error) {
	return c.caller.Call(ctx, c.name, nil)
}
