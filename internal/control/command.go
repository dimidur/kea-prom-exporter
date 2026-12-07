// Package control decodes the reply of a control command sent through a
// Command.
package control

// What a control command bound to its Kea provides, and how its reply is
// decoded.
//
// One reason to change: what a command provides, or how its reply is
// decoded.

import (
	"context"
	"encoding/json"
	"fmt"
)

// Command is one control command bound to the Kea it is sent to.
type Command interface {
	// Name is the control command.
	Name() string
	// Send sends the command and returns the arguments of Kea's reply.
	Send(ctx context.Context) (json.RawMessage, error)
}

// Send sends command and returns the arguments of its reply decoded as
// Decoded. The error of a failed command is returned as it is.
func Send[Decoded any](ctx context.Context, command Command) (Decoded, error) {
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
