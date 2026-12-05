package scrape

// How a part's command is sent, and its reply decoded.
//
// One reason to change: what a part may ask of Kea.

import (
	"context"
	"encoding/json"
	"fmt"
)

// Caller sends one control command to Kea and returns the arguments of its
// reply. Each call bounds itself with a deadline of its own, and callers pass
// a context without one, so a slow command cannot eat into the time of the
// next; the longest scrape, and the shutdown grace built on it, rely on that.
type Caller interface {
	Call(ctx context.Context, command string) (json.RawMessage, error)
}

// BoundCommand is one control command bound to the Kea it is sent to: all a
// part can send, so the command it sends is the one its health is reported
// under.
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
// Decoded. The error of a failed command is returned as it is: the round
// logs it beside the command's name.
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
