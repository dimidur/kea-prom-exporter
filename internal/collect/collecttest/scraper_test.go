package collecttest

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for scraper.go: one scraper run on its own, and the stub command it
// sends.

// sendingScraper is a scraper that sends its command, exports nothing, and
// returns what the command returned.
type sendingScraper struct{ name string }

// Command is the scraper's command.
func (s sendingScraper) Command() string { return s.name }

// Describe sends nothing.
func (sendingScraper) Describe(chan<- *prometheus.Desc) {}

// Scrape sends the command and returns its error.
func (sendingScraper) Scrape(ctx context.Context, command collect.BoundCommand, _ chan<- prometheus.Metric) error {
	_, err := command.Send(ctx)
	return err
}

func TestAStubCommandSendsItsArgumentsOrFailsWithItsError(t *testing.T) {
	// A stub command returns the arguments it was set with; an error
	// set wins.

	// Arrange
	failure := errors.New("refused")
	succeeding := StubCommand{Command: "status-get", Arguments: json.RawMessage(`{}`)}
	failing := StubCommand{Command: "status-get", Arguments: json.RawMessage(`{}`), Err: failure}

	// Act
	arguments, succeedErr := succeeding.Send(t.Context())
	_, failErr := failing.Send(t.Context())

	// Assert
	if succeeding.Name() != "status-get" || succeedErr != nil || string(arguments) != `{}` {
		t.Errorf("succeeding command = %s, %s, %v", succeeding.Name(), arguments, succeedErr)
	}
	if !errors.Is(failErr, failure) {
		t.Errorf("failing command error = %v, want %v", failErr, failure)
	}
}

func TestAScraperCollectorRunsOneScraperAsARegistryDoes(t *testing.T) {
	// A scraper on its own is gathered under its own command, and the
	// scrape's error stays readable.

	// Arrange
	collector := NewScraperCollector(sendingScraper{name: "first"}, json.RawMessage(`{}`))
	failing := &ScraperCollector{Scraper: sendingScraper{name: "first"}, Command: StubCommand{Err: errors.New("no reply")}}

	// Act
	families := promtest.Gather(t, collector)
	promtest.Gather(t, failing)

	// Assert
	if len(families) != 0 || collector.Err != nil || collector.Command.Name() != "first" {
		t.Errorf("gathered %d families with %v under %q, want none, no error, the scraper's command",
			len(families), collector.Err, collector.Command.Name())
	}
	if failing.Err == nil {
		t.Error("the failed scrape's error was not kept")
	}
}
