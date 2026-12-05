package scrapetest

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/scrape"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for parts.go: one part on its own, and the command it is answered
// with.

// sendingPart is a part that sends its command, exports nothing, and returns
// what the command returned.
type sendingPart struct{ name string }

// Command is the part's command.
func (p sendingPart) Command() string { return p.name }

// Describe sends nothing.
func (sendingPart) Describe(chan<- *prometheus.Desc) {}

// Scrape sends the command and returns its error.
func (sendingPart) Scrape(ctx context.Context, command scrape.BoundCommand, _ chan<- prometheus.Metric) error {
	_, err := command.Send(ctx)
	return err
}

func TestAnAnsweredCommandSendsItsArgumentsOrFailsWithItsError(t *testing.T) {
	// A part test sets what its command returns; an error set wins.

	// Arrange
	failure := errors.New("refused")
	answering := AnsweredCommand{Command: "status-get", Arguments: json.RawMessage(`{}`)}
	failing := AnsweredCommand{Command: "status-get", Arguments: json.RawMessage(`{}`), Err: failure}

	// Act
	arguments, answerErr := answering.Send(t.Context())
	_, failErr := failing.Send(t.Context())

	// Assert
	if answering.Name() != "status-get" || answerErr != nil || string(arguments) != `{}` {
		t.Errorf("answering command = %s, %s, %v", answering.Name(), arguments, answerErr)
	}
	if !errors.Is(failErr, failure) {
		t.Errorf("failing command error = %v, want %v", failErr, failure)
	}
}

func TestAnsweringReadsOnePartAsARegistryDoes(t *testing.T) {
	// A part test gathers a part on its own, answered under the part's own
	// command, and the scrape's error stays readable.

	// Arrange
	collector := Answering(sendingPart{name: "first"}, json.RawMessage(`{}`))
	failing := &PartCollector{Part: sendingPart{name: "first"}, Command: AnsweredCommand{Err: errors.New("no reply")}}

	// Act
	families := Gather(t, collector)
	Gather(t, failing)

	// Assert
	if len(families) != 0 || collector.Err != nil || collector.Command.Name() != "first" {
		t.Errorf("gathered %d families with %v under %q, want none, no error, the part's command",
			len(families), collector.Err, collector.Command.Name())
	}
	if failing.Err == nil {
		t.Error("the failed scrape's error was not kept")
	}
}
