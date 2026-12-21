// Package collecttest provides test doubles of what collect depends on, the
// statistics collect leaves unmapped, and readers of what it logs.
package collecttest

// A Kea that answers each command from a table.
//
// One reason to change: how the fake Kea answers a command.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"
)

// Call is one command a Kea received, with its arguments, nil when it had
// none, and what its context held when it arrived.
type Call struct {
	Command   string
	Arguments json.RawMessage
	// Deadline is the context's deadline, the zero time when it had none.
	Deadline time.Time
	CtxErr   error
}

// Kea is a collect.Caller that answers each command with the arguments
// Replies holds for it. A command Errs holds an error for fails with that
// error, unwrapped, whatever its reply. A command with neither fails with an
// error naming the command, and any command fails with its context's error
// once that is done. Every call is recorded with its arguments and what its
// context held, and passed to OnCall when that is set. Call is safe for
// concurrent use.
type Kea struct {
	Replies map[string]json.RawMessage
	Errs    map[string]error
	OnCall  func(command string)

	mu    sync.Mutex
	calls []Call
}

// Call records command with its arguments and answers it as described on
// Kea.
func (k *Kea) Call(ctx context.Context, command string, arguments json.RawMessage) (json.RawMessage, error) {
	deadline, _ := ctx.Deadline()
	k.mu.Lock()
	k.calls = append(k.calls, Call{Command: command, Arguments: arguments, Deadline: deadline, CtxErr: ctx.Err()})
	k.mu.Unlock()
	if k.OnCall != nil {
		k.OnCall(command)
	}

	// A done context fails the call, as it does for a real client.
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("fake kea, %q: %w", command, err)
	}
	if err := k.Errs[command]; err != nil {
		return nil, err
	}
	reply, ok := k.Replies[command]
	if !ok || reply == nil {
		return nil, noReply(command)
	}
	return reply, nil
}

// Calls returns the calls received so far.
func (k *Kea) Calls() []Call {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.calls)
}

// Commands returns the command of each call received so far, in order.
func (k *Kea) Commands() []string {
	var commands []string
	for _, call := range k.Calls() {
		commands = append(commands, call.Command)
	}
	return commands
}

// noReply is the error a Kea fails command with when it has no reply for it.
func noReply(command string) error {
	return fmt.Errorf("fake kea, %q: no reply configured", command)
}
