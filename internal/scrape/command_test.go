package scrape_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/scrape"
	"github.com/dimidur/kea-prom-exporter/internal/scrape/scrapetest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for command.go: sending a part's command and decoding its reply.

func TestAReplyArrivesDecodedAsThePartAsks(t *testing.T) {
	// A part reads its reply through Send, so the arguments arrive decoded as
	// the type the part names.

	// Arrange
	command := scrapetest.AnsweredCommand{Command: "status-get", Arguments: json.RawMessage(`{"pid":7}`)}

	// Act
	got, err := scrape.Send[struct{ PID int }](t.Context(), command)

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
	command := scrapetest.AnsweredCommand{Command: "status-get", Err: failure}

	// Act
	_, err := scrape.Send[struct{}](t.Context(), command)

	// Assert
	if err != failure {
		t.Errorf("err = %v, want the command's own error unchanged", err)
	}
}

func TestAReplyThatDoesNotDecodeNamesItsCommand(t *testing.T) {
	// A reply whose arguments are not the shape a part expects is Kea drift
	// in that command, so the error has to say which command, and keep the
	// decoder's reason.

	// Arrange
	command := scrapetest.AnsweredCommand{Command: "status-get", Arguments: json.RawMessage(`{"pid":"seven"}`)}

	// Act
	_, err := scrape.Send[struct{ PID int }](t.Context(), command)

	// Assert
	var typeErr *json.UnmarshalTypeError
	if err == nil || !strings.Contains(err.Error(), "decode status-get arguments") || !errors.As(err, &typeErr) {
		t.Errorf("err = %v, want it to name status-get and wrap the decode error", err)
	}
}

// argumentsPart is a part that records the name its bound command was sent
// under and the arguments it got back.
type argumentsPart struct {
	name      string
	sentAs    string
	arguments json.RawMessage
}

// Command is the command the part is named after.
func (p *argumentsPart) Command() string { return p.name }

// Describe sends nothing: the part exports no family.
func (p *argumentsPart) Describe(chan<- *prometheus.Desc) {}

// Scrape sends the command and records what it was sent as and got back.
func (p *argumentsPart) Scrape(ctx context.Context, command scrape.BoundCommand, _ chan<- prometheus.Metric) error {
	p.sentAs = command.Name()
	arguments, err := command.Send(ctx)
	p.arguments = arguments
	return err
}

func TestTheRoundSendsEachCommandThroughItsCaller(t *testing.T) {
	// A part's command reaches Kea under the part's own name, through the
	// caller the round was given, and the reply comes back as Kea sent it.

	// Arrange
	kea := &scrapetest.Kea{Replies: map[string]json.RawMessage{"status-get": json.RawMessage(`{"pid":7}`)}}
	part := &argumentsPart{name: "status-get"}
	collector := scrape.NewCollector(kea, []scrape.Part{part}, scrapetest.Report(scrapetest.QuietLogger))

	// Act
	scrapetest.CollectAll(collector)

	// Assert
	if part.sentAs != "status-get" || string(part.arguments) != `{"pid":7}` {
		t.Errorf("part sent %q and got %s, want status-get and Kea's reply", part.sentAs, part.arguments)
	}
}
