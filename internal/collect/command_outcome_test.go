package collect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
)

// Tests for command_outcome.go: how each command of a scraper went in one
// round.

func TestARecordedCommandWentAsItsCallAndItsScraperSay(t *testing.T) {
	// A round tells a command that succeeded from one never sent by what was
	// sent, and a failure comes from the call itself or from the scraper,
	// which reports a reply it could not read with Fail and the metrics read
	// last sent in place of new ones with Stale. A command keeps its first
	// failure until a failure that wraps it, adding to it, replaces it, and
	// Stale marks it stale whichever came first.
	refusal := errors.New("refused")
	unreadable := errors.New("decode first arguments: bad")
	addedTo := fmt.Errorf("%w: and why", refusal)
	tests := []struct {
		name    string
		script  func(ctx context.Context, recorder *outcomeRecorder)
		command string
		want    commandOutcome
	}{
		{"not sent", func(context.Context, *outcomeRecorder) {}, "first", commandOutcome{kind: notSent}},
		{
			"answered", func(ctx context.Context, recorder *outcomeRecorder) { _, _ = recorder.Call(ctx, "first", nil) },
			"first", commandOutcome{kind: succeeded},
		},
		{
			"refused", func(ctx context.Context, recorder *outcomeRecorder) { _, _ = recorder.Call(ctx, "refused", nil) },
			"refused", commandOutcome{kind: failed, err: refusal},
		},
		{
			"unreadable", func(ctx context.Context, recorder *outcomeRecorder) {
				_, _ = recorder.Call(ctx, "first", nil)
				recorder.Fail("first", unreadable)
			}, "first", commandOutcome{kind: failed, err: unreadable},
		},
		{
			"refused, then stale", func(ctx context.Context, recorder *outcomeRecorder) {
				_, err := recorder.Call(ctx, "refused", nil)
				recorder.Stale("refused", err)
			}, "refused", commandOutcome{kind: failed, err: refusal, stale: true},
		},
		{
			"stale, then failed again", func(_ context.Context, recorder *outcomeRecorder) {
				recorder.Stale("first", unreadable)
				recorder.Fail("first", refusal)
			}, "first", commandOutcome{kind: failed, err: unreadable, stale: true},
		},
		{
			"refused, then the refusal added to", func(ctx context.Context, recorder *outcomeRecorder) {
				_, _ = recorder.Call(ctx, "refused", nil)
				recorder.Stale("refused", addedTo)
			}, "refused", commandOutcome{kind: failed, err: addedTo, stale: true},
		},
		{
			"refused, then answered", func(ctx context.Context, recorder *outcomeRecorder) {
				_, _ = recorder.Call(ctx, "first", nil)
				recorder.Fail("first", refusal)
				_, _ = recorder.Call(ctx, "first", nil)
			}, "first", commandOutcome{kind: failed, err: refusal},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := &collecttest.Kea{
				Replies: map[string]json.RawMessage{"first": json.RawMessage(`{}`)},
				Errs:    map[string]error{"refused": refusal},
			}
			recorder := newOutcomeRecorder(kea, []string{"first", "refused"})

			// Act
			testCase.script(t.Context(), recorder)

			// Assert
			if got := recorder.outcome(testCase.command); got != testCase.want {
				t.Errorf("%s = %+v, want %+v", testCase.command, got, testCase.want)
			}
		})
	}
}

func TestACallSendsItsArgumentsAndReturnsKeasReply(t *testing.T) {
	// A scraper reads Kea's reply, or the call's own error, through the
	// recorder as it would through the caller, and its arguments reach Kea.

	// Arrange
	refused := errors.New("refused")
	kea := &collecttest.Kea{
		Replies: map[string]json.RawMessage{"first": json.RawMessage(`{"pid":7}`)},
		Errs:    map[string]error{"second": refused},
	}
	recorder := newOutcomeRecorder(kea, []string{"first", "second"})
	arguments := json.RawMessage(`{"limit":2}`)

	// Act
	reply, answered := recorder.Call(t.Context(), "first", arguments)
	_, failure := recorder.Call(t.Context(), "second", nil)

	// Assert
	if answered != nil || string(reply) != `{"pid":7}` || failure != refused {
		t.Errorf("first = %s, %v and second %v; want Kea's reply, and second's own error", reply, answered, failure)
	}
	if calls := kea.Calls(); len(calls) != 2 || string(calls[0].Arguments) != string(arguments) {
		t.Errorf("calls = %+v, want both sent, first with its arguments", calls)
	}
}

func TestAnUndeclaredCommandFailsEveryDeclaredOne(t *testing.T) {
	// A command the scraper does not declare has no health of its own to
	// report, so it is not sent, and sending or reporting on it fails every
	// command the scraper declares, saying which command strayed, whatever
	// the scraper reports before or after.
	tests := []struct {
		name   string
		script func(ctx context.Context, recorder *outcomeRecorder)
	}{
		{"sent", func(ctx context.Context, recorder *outcomeRecorder) { _, _ = recorder.Call(ctx, "other", nil) }},
		{"failed", func(_ context.Context, recorder *outcomeRecorder) { recorder.Fail("other", errors.New("refused")) }},
		{"stale", func(_ context.Context, recorder *outcomeRecorder) { recorder.Stale("other", errors.New("refused")) }},
		{"sent, then a declared one stale", func(ctx context.Context, recorder *outcomeRecorder) {
			_, _ = recorder.Call(ctx, "other", nil)
			recorder.Stale("first", errors.New("refused"))
		}},
		{"sent, then another", func(ctx context.Context, recorder *outcomeRecorder) {
			_, _ = recorder.Call(ctx, "other", nil)
			_, _ = recorder.Call(ctx, "another", nil)
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"first": json.RawMessage(`{}`), "other": json.RawMessage(`{}`)}}
			recorder := newOutcomeRecorder(kea, []string{"first", "second"})
			_, _ = recorder.Call(t.Context(), "first", nil)
			recorder.Stale("second", errors.New("refused"))

			// Act
			testCase.script(t.Context(), recorder)

			// Assert
			if sent := kea.Commands(); len(sent) != 1 {
				t.Errorf("Kea was sent %v, want first alone", sent)
			}
			for _, name := range []string{"first", "second"} {
				outcome := recorder.outcome(name)
				if !outcome.metricsMissing() || !errors.Is(outcome.err, errUndeclaredCommand) ||
					outcome.err.Error() != errUndeclaredCommand.Error()+": other" {
					t.Errorf("%s = %+v, want failed, not stale, naming other as undeclared", name, outcome)
				}
			}
		})
	}
}

func TestCallingAnUndeclaredCommandReturnsItsOwnFailure(t *testing.T) {
	// The scraper that calls a command it does not declare gets no reply and
	// that command's own failure, even after another undeclared command, while
	// the declared commands keep failing with the first.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{
		"other": json.RawMessage(`{}`), "another": json.RawMessage(`{}`),
	}}
	recorder := newOutcomeRecorder(kea, []string{"first"})

	// Act
	otherReply, otherErr := recorder.Call(t.Context(), "other", nil)
	anotherReply, anotherErr := recorder.Call(t.Context(), "another", nil)

	// Assert
	for _, call := range []struct {
		command string
		reply   json.RawMessage
		err     error
	}{{"other", otherReply, otherErr}, {"another", anotherReply, anotherErr}} {
		if call.reply != nil || !errors.Is(call.err, errUndeclaredCommand) ||
			call.err.Error() != errUndeclaredCommand.Error()+": "+call.command {
			t.Errorf("Call(%s) = %s, %v; want no reply and a failure naming %s as undeclared",
				call.command, call.reply, call.err, call.command)
		}
	}
	if outcome := recorder.outcome("first"); outcome.err != otherErr {
		t.Errorf("first = %+v, want failed with other's failure", outcome)
	}
}

func TestAnOutcomeSaysWhetherItsMetricsAreMissingAndWhetherItWasCancelled(t *testing.T) {
	// A command's metrics are missing only when it failed and nothing stood
	// in for them, and only a failure whose context was cancelled is a
	// cancellation, however it is wrapped.
	cancelled := fmt.Errorf("kea call: %w", context.Canceled)
	refused := errors.New("refused")
	tests := []struct {
		name                      string
		outcome                   commandOutcome
		metricsMissing, cancelled bool
	}{
		{"not sent", commandOutcome{kind: notSent}, false, false},
		{"succeeded", commandOutcome{kind: succeeded}, false, false},
		{"failed", commandOutcome{kind: failed, err: refused}, true, false},
		{"failed, stale", commandOutcome{kind: failed, err: refused, stale: true}, false, false},
		{"cancelled", commandOutcome{kind: failed, err: cancelled}, true, true},
		{"cancelled, stale", commandOutcome{kind: failed, err: cancelled, stale: true}, false, true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			outcome := testCase.outcome

			// Act
			metricsMissing, cancelled := outcome.metricsMissing(), outcome.cancelled()

			// Assert
			if metricsMissing != testCase.metricsMissing || cancelled != testCase.cancelled {
				t.Errorf("metricsMissing %v, cancelled %v; want %v and %v",
					metricsMissing, cancelled, testCase.metricsMissing, testCase.cancelled)
			}
		})
	}
}
