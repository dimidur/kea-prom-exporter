package collect_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/control"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for caller.go: sending a scraper's command through the round's
// caller.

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
func (s *recordingScraper) Scrape(ctx context.Context, command control.Command, _ chan<- prometheus.Metric) error {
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
	collector := collect.New(kea, []collect.Scraper{recording}, logtest.QuietLogger, clocktest.Stopped)

	// Act
	promtest.CollectAll(collector)

	// Assert
	if recording.sentAs != "status-get" || string(recording.arguments) != `{"pid":7}` {
		t.Errorf("scraper sent %q and got %s, want status-get and Kea's reply", recording.sentAs, recording.arguments)
	}
}
