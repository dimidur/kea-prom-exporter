package collect

// Sending a control command to Kea, and decoding its reply.
//
// One reason to change: how a command is sent, or its reply decoded.

import (
	"context"
	"encoding/json"
	"fmt"
)

// Caller sends one control command to Kea and returns the arguments of its
// reply, bounding each call with a deadline of its own.
type Caller interface {
	Call(ctx context.Context, command string) (json.RawMessage, error)
}

// BoundCommand is one control command bound to the Kea it is sent to.
type BoundCommand interface {
	// Name is the control command.
	Name() string
	// Send sends the command and returns the arguments of Kea's reply.
	Send(ctx context.Context) (json.RawMessage, error)
}

// callerCommand is a BoundCommand sent through a Caller.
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

// Send sends command and returns the arguments of its reply decoded as
// Decoded. The error of a failed command is returned as it is.
func Send[Decoded any](ctx context.Context, command BoundCommand) (Decoded, error) {
	var decoded Decoded
	arguments, err := command.Send(ctx)
	if err != nil {
		return decoded, err
	}
	if err := json.Unmarshal(arguments, &decoded); err != nil {
		return decoded, fmt.Errorf("decode %s arguments: %w", command.Name(), err)
	}
	return decoded, nil
}
