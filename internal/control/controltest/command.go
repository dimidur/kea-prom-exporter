// Package controltest provides a stub of control.Command.
package controltest

// A control command whose reply is set in advance.
//
// One reason to change: what a stubbed command can be set to return.

import (
	"context"
	"encoding/json"
)

// StubCommand is a control.Command named Command whose Send returns
// Arguments, or fails with Err when that is set.
type StubCommand struct {
	Command   string
	Arguments json.RawMessage
	Err       error
}

// Name returns Command.
func (c StubCommand) Name() string { return c.Command }

// Send returns Arguments, or Err when that is set.
func (c StubCommand) Send(context.Context) (json.RawMessage, error) {
	if c.Err != nil {
		return nil, c.Err
	}
	return c.Arguments, nil
}
