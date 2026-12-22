package collect

// How each command of a scraper went in one round, recorded as the scraper
// sends its commands and reads their replies.
//
// One reason to change: what a round learns of each command's outcome.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// errUndeclaredCommand is the failure of a scraper that sends, or reports
// on, a command it does not declare.
var errUndeclaredCommand = errors.New("command not declared by its scraper")

// outcomeKind is how a command went in one round.
type outcomeKind int

const (
	notSent outcomeKind = iota
	succeeded
	failed
)

// commandOutcome is how a command went in one round, and for a failed one
// the failure. The zero value is a command not sent.
type commandOutcome struct {
	kind outcomeKind
	// err is nil unless kind is failed.
	err error
	// stale is whether the scraper sent the metrics it read last in place of
	// what the command would have yielded.
	stale bool
}

// metricsMissing is whether the command failed and nothing stood in for what
// it would have yielded.
func (o commandOutcome) metricsMissing() bool { return o.kind == failed && !o.stale }

// cancelled is whether the command failed because the context it was sent
// under was cancelled, by whoever the round runs for, such as a scrape whose
// client went away.
func (o commandOutcome) cancelled() bool {
	return o.kind == failed && errors.Is(o.err, context.Canceled)
}

// outcomeRecorder sends a scraper's commands through caller and records how
// each went in one round: whether it was sent, and how it failed, as the
// call itself or the scraper reports it. Only the commands declared may be
// sent or reported on: once the scraper strays to any other, every declared
// command has failed with that, whatever else is recorded. It is not safe
// for concurrent use.
type outcomeRecorder struct {
	caller   Caller
	declared []string
	outcomes map[string]commandOutcome
	// strayed is the failure of the first undeclared command sent or
	// reported on, nil while there is none.
	strayed error
}

// newOutcomeRecorder returns an outcomeRecorder of the commands declared,
// sending through caller, with nothing sent yet.
func newOutcomeRecorder(caller Caller, declared []string) *outcomeRecorder {
	return &outcomeRecorder{caller: caller, declared: declared, outcomes: map[string]commandOutcome{}}
}

// Call sends command with its arguments through the caller and returns the
// arguments of Kea's reply, recording that it succeeded or, as Fail does,
// its failure. A command not declared is not sent.
func (r *outcomeRecorder) Call(ctx context.Context, command string, arguments json.RawMessage) (json.RawMessage, error) {
	if !slices.Contains(r.declared, command) {
		err := undeclared(command)
		r.recordStray(err)
		return nil, err
	}
	reply, err := r.caller.Call(ctx, command, arguments)
	if err != nil {
		r.Fail(command, err)
		return nil, err
	}
	if _, recorded := r.outcomes[command]; !recorded {
		r.outcomes[command] = commandOutcome{kind: succeeded}
	}
	return reply, nil
}

// Fail records that command failed with err, unless a failure is recorded
// for it already that err does not wrap: a failure stands until one that
// adds to it replaces it.
func (r *outcomeRecorder) Fail(command string, err error) {
	r.record(command, err, false)
}

// Stale records that command failed with err, as Fail does, and that the
// scraper sent the metrics it read last in place of what the command would
// have yielded.
func (r *outcomeRecorder) Stale(command string, err error) {
	r.record(command, err, true)
}

// record records command's failure as Fail and Stale describe, stale when
// stale is true.
func (r *outcomeRecorder) record(command string, err error, stale bool) {
	if !slices.Contains(r.declared, command) {
		r.recordStray(undeclared(command))
		return
	}
	outcome := r.outcomes[command]
	if outcome.kind != failed || errors.Is(err, outcome.err) {
		outcome.kind, outcome.err = failed, err
	}
	outcome.stale = outcome.stale || stale
	r.outcomes[command] = outcome
}

// undeclared returns the failure of sending or reporting on command, which
// its scraper does not declare, naming the command.
func undeclared(command string) error {
	return fmt.Errorf("%w: %s", errUndeclaredCommand, command)
}

// recordStray records err as the failure of an undeclared command, unless one
// is recorded already.
func (r *outcomeRecorder) recordStray(err error) {
	if r.strayed == nil {
		r.strayed = err
	}
}

// outcome returns how command went in the round.
func (r *outcomeRecorder) outcome(command string) commandOutcome {
	if r.strayed != nil {
		return commandOutcome{kind: failed, err: r.strayed}
	}
	return r.outcomes[command]
}
