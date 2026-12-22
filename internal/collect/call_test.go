package collect

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
)

// Tests for call.go: sending a command and reading the arguments of its
// reply.

// isDecodeFailureOf reports whether outcome is command's failure because its
// reply's arguments did not decode: its metrics are missing, and its error
// wraps the decoder's and names command.
func isDecodeFailureOf(outcome commandOutcome, command string) bool {
	return outcome.metricsMissing() && errors.As(outcome.err, new(*json.UnmarshalTypeError)) &&
		strings.HasPrefix(outcome.err.Error(), "decode "+command+" arguments: ")
}

func TestAReplyArrivesDecodedAsTheTypeAsked(t *testing.T) {
	// A reply read through decode arrives decoded as the type decode is
	// given, its command sent without arguments and recorded as succeeded.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"status-get": json.RawMessage(`{"pid":7}`)}}
	recorder := newOutcomeRecorder(kea, []string{"status-get"})

	// Act
	got, err := decode[struct{ PID int }](t.Context(), recorder, "status-get")

	// Assert
	if err != nil || got.PID != 7 {
		t.Errorf("decode = %+v, %v, want pid 7", got, err)
	}
	if calls := kea.Calls(); len(calls) != 1 || calls[0].Arguments != nil || recorder.outcome("status-get").kind != succeeded {
		t.Errorf("calls %+v, outcome %+v; want status-get sent once without arguments, and succeeded",
			calls, recorder.outcome("status-get"))
	}
}

func TestAFailedCommandIsReportedAsItIs(t *testing.T) {
	// The round logs a failed command's error beside the command's name, so
	// wrapping it here would repeat the name in every failed-command line.

	// Arrange
	failure := errors.New(`kea call "status-get": refused`)
	kea := &collecttest.Kea{Errs: map[string]error{"status-get": failure}}
	recorder := newOutcomeRecorder(kea, []string{"status-get"})

	// Act
	_, err := decode[struct{}](t.Context(), recorder, "status-get")

	// Assert
	if err != failure || recorder.outcome("status-get").err != failure {
		t.Errorf("err = %v, recorded %v; want the command's own error unchanged", err, recorder.outcome("status-get").err)
	}
}

func TestAReplyThatDoesNotDecodeFailsItsCommand(t *testing.T) {
	// A reply whose arguments are not the shape asked for is Kea drift in
	// that command: it fails the command, whose metrics are missing, and the
	// error says which command and keeps the decoder's reason.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"status-get": json.RawMessage(`{"pid":"seven"}`)}}
	recorder := newOutcomeRecorder(kea, []string{"status-get"})

	// Act
	got, err := decode[struct{ PID int }](t.Context(), recorder, "status-get")

	// Assert
	if outcome := recorder.outcome("status-get"); !isDecodeFailureOf(outcome, "status-get") || outcome.err != err {
		t.Errorf("decode = %+v, %v and status-get went %+v; want it failed by an error naming status-get "+
			"that wraps the decode error, and that error returned", got, err, outcome)
	}
}
