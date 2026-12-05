// Package scrapetest is what tests need around a scrape: a fake Kea, a part
// on its own and the command it is answered with, what a collector reports
// to, and readers for the metrics and logs a scrape leaves. Only tests import
// it.
package scrapetest

// A Kea that answers from a table, so a scrape is tested without a server.
//
// One reason to change: what a test needs Kea to answer.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
)

// Call is one command a Kea received, with what its context held when it
// arrived.
type Call struct {
	Command     string
	HadDeadline bool
	CtxErr      error
}

// Kea is a scrape.Caller that answers each command with the arguments Replies
// holds for it. A command with no reply fails with noReply, and any command
// fails with its context's error once that is done. Every call is recorded
// with what its context held, and passed to OnCall when that is set; Collect
// may run concurrently, so the record is locked.
type Kea struct {
	Replies map[string]json.RawMessage
	OnCall  func(command string)

	mu    sync.Mutex
	calls []Call
}

// Call records command and answers it as described on Kea.
func (k *Kea) Call(ctx context.Context, command string) (json.RawMessage, error) {
	_, hadDeadline := ctx.Deadline()
	k.mu.Lock()
	k.calls = append(k.calls, Call{Command: command, HadDeadline: hadDeadline, CtxErr: ctx.Err()})
	k.mu.Unlock()
	if k.OnCall != nil {
		k.OnCall(command)
	}

	// A done context fails the call, as it does for a real client.
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("fake kea, %q: %w", command, err)
	}
	arguments, ok := k.Replies[command]
	if !ok || arguments == nil {
		return nil, noReply(command)
	}
	return arguments, nil
}

// Calls returns the calls received so far.
func (k *Kea) Calls() []Call {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.calls)
}

// noReply is the error a Kea fails command with when it has no reply for it.
func noReply(command string) error {
	return fmt.Errorf("fake kea, %q: no reply configured", command)
}
