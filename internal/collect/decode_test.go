package collect_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
)

// Tests for decode.go: decoding the arguments of a command's reply.

func TestAReplyArrivesDecodedAsTheTypeAsked(t *testing.T) {
	// A reply read through decode arrives decoded as the type decode is
	// given.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"status-get": json.RawMessage(`{"pid":7}`)}}
	command := collect.NewCommand(kea, "status-get")

	// Act
	got, err := collect.Decode[struct{ PID int }](t.Context(), command)

	// Assert
	if err != nil || got.PID != 7 {
		t.Errorf("Decode = %+v, %v, want pid 7", got, err)
	}
}

func TestAFailedCommandIsReportedAsItIs(t *testing.T) {
	// The round logs a failed command's error beside the command's name, so
	// wrapping it here would repeat the name in every failed-command line.

	// Arrange
	failure := errors.New(`kea call "status-get": refused`)
	kea := &collecttest.Kea{Errs: map[string]error{"status-get": failure}}
	command := collect.NewCommand(kea, "status-get")

	// Act
	_, err := collect.Decode[struct{}](t.Context(), command)

	// Assert
	if err != failure {
		t.Errorf("err = %v, want the command's own error unchanged", err)
	}
}

func TestAReplyThatDoesNotDecodeNamesItsCommand(t *testing.T) {
	// A reply whose arguments are not the shape asked for is Kea drift in
	// that command, so the error has to say which command, and keep the
	// decoder's reason.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"status-get": json.RawMessage(`{"pid":"seven"}`)}}
	command := collect.NewCommand(kea, "status-get")

	// Act
	got, err := collect.Decode[struct{ PID int }](t.Context(), command)

	// Assert
	var typeErr *json.UnmarshalTypeError
	if err == nil || !strings.Contains(err.Error(), "decode status-get arguments") || !errors.As(err, &typeErr) {
		t.Errorf("Decode = %+v, %v, want an error naming status-get that wraps the decode error", got, err)
	}
}
