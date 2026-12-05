package scrapetest

// One part on its own, answered as a round would answer it, so a part is
// tested apart from the round.
//
// One reason to change: what a part test needs to hand a part, or read from
// it.

import (
	"context"
	"encoding/json"

	"github.com/dimidur/kea-prom-exporter/internal/scrape"
	"github.com/prometheus/client_golang/prometheus"
)

// AnsweredCommand is a scrape.BoundCommand for Command that Kea answers with
// Arguments, or fails with Err when that is set.
type AnsweredCommand struct {
	Command   string
	Arguments json.RawMessage
	Err       error
}

// Name is the command answered.
func (c AnsweredCommand) Name() string { return c.Command }

// Send returns the answer's arguments, or its error.
func (c AnsweredCommand) Send(context.Context) (json.RawMessage, error) {
	if c.Err != nil {
		return nil, c.Err
	}
	return c.Arguments, nil
}

// PartCollector is one part on its own as a prometheus.Collector, scraping
// Command on every collection, so a part is read the way a registry reads
// it. Err is what the last scrape returned.
type PartCollector struct {
	Part    scrape.Part
	Command scrape.BoundCommand
	Err     error
}

// Answering is part on its own, with Kea answering the part's own command
// with arguments.
func Answering(part scrape.Part, arguments json.RawMessage) *PartCollector {
	return &PartCollector{Part: part, Command: AnsweredCommand{Command: part.Command(), Arguments: arguments}}
}

// Describe sends the part's families.
func (c *PartCollector) Describe(out chan<- *prometheus.Desc) { c.Part.Describe(out) }

// Collect scrapes the part and keeps its error.
func (c *PartCollector) Collect(out chan<- prometheus.Metric) {
	c.Err = c.Part.Scrape(context.Background(), c.Command, out)
}
