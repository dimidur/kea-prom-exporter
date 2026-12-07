package collect_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for command.go: sending a control command and decoding its reply.

func TestAReplyArrivesDecodedAsTheTypeAsked(t *testing.T) {
	// A reply read through Send arrives decoded as the type Send is given.

	// Arrange
	command := collecttest.StubCommand{Command: "status-get", Arguments: json.RawMessage(`{"pid":7}`)}

	// Act
	got, err := collect.Send[struct{ PID int }](t.Context(), command)

	// Assert
	if err != nil || got.PID != 7 {
		t.Errorf("Send = %+v, %v, want pid 7", got, err)
	}
}

func TestAFailedCommandIsReportedAsItIs(t *testing.T) {
	// The round logs a failed command's error beside the command's name, so
	// wrapping it here would repeat the name in every failed-command line.

	// Arrange
	failure := errors.New(`kea call "status-get": refused`)
	command := collecttest.StubCommand{Command: "status-get", Err: failure}

	// Act
	_, err := collect.Send[struct{}](t.Context(), command)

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
	command := collecttest.StubCommand{Command: "status-get", Arguments: json.RawMessage(`{"pid":"seven"}`)}

	// Act
	_, err := collect.Send[struct{ PID int }](t.Context(), command)

	// Assert
	var typeErr *json.UnmarshalTypeError
	if err == nil || !strings.Contains(err.Error(), "decode status-get arguments") || !errors.As(err, &typeErr) {
		t.Errorf("err = %v, want it to name status-get and wrap the decode error", err)
	}
}

// recordingScraper is a scraper that records the name its bound command was
// sent under and the arguments it got back.
type recordingScraper struct {
	name      string
	sentAs    string
	arguments json.RawMessage
}

// Command is the command the scraper is named after.
func (s *recordingScraper) Command() string { return s.name }

// Describe sends nothing: the scraper exports no family.
func (s *recordingScraper) Describe(chan<- *prometheus.Desc) {}

// Scrape sends the command and records what it was sent as and got back.
func (s *recordingScraper) Scrape(ctx context.Context, command collect.BoundCommand, _ chan<- prometheus.Metric) error {
	s.sentAs = command.Name()
	arguments, err := command.Send(ctx)
	s.arguments = arguments
	return err
}

func TestTheRoundSendsEachCommandThroughItsCaller(t *testing.T) {
	// A scraper's command reaches Kea under the scraper's own name, through
	// the caller the round was given, and the reply comes back as Kea sent
	// it.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"status-get": json.RawMessage(`{"pid":7}`)}}
	recording := &recordingScraper{name: "status-get"}
	collector := collect.New(kea, []collect.Scraper{recording}, logtest.QuietLogger, collecttest.Stopped)

	// Act
	promtest.CollectAll(collector)

	// Assert
	if recording.sentAs != "status-get" || string(recording.arguments) != `{"pid":7}` {
		t.Errorf("scraper sent %q and got %s, want status-get and Kea's reply", recording.sentAs, recording.arguments)
	}
}
