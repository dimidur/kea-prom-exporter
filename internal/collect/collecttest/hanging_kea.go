package collecttest

// A Kea that never answers.
//
// One reason to change: how the fake of a hung Kea behaves.

import (
	"context"
	"encoding/json"
)

// HangingKea is a collect.Caller that never answers: each call waits until
// its context is done, and fails with the context's error.
type HangingKea struct{}

// Call waits for ctx and returns its error.
func (HangingKea) Call(ctx context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
