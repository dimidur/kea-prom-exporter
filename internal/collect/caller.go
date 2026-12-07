package collect

// Sending a scraper's control command through the round's caller.
//
// One reason to change: how a round reaches Kea.

import (
	"context"
	"encoding/json"
)

// Caller sends one control command to Kea and returns the arguments of its
// reply, bounding each call with a deadline of its own.
type Caller interface {
	Call(ctx context.Context, command string) (json.RawMessage, error)
}

// callerCommand is a control command sent through a Caller.
type callerCommand struct {
	caller Caller
	name   string
}

// Name is the control command.
func (c callerCommand) Name() string { return c.name }

// Send sends the command through the caller.
func (c callerCommand) Send(ctx context.Context) (json.RawMessage, error) {
	return c.caller.Call(ctx, c.name)
}
