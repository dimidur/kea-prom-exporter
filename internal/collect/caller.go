package collect

// The Caller that sends a control command to Kea.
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
