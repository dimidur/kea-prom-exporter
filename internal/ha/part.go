package ha

// The status-get part of a scrape, as far as the HA hook is concerned:
// sending the command and reading the HA payload from its reply.
//
// One reason to change: how the HA payload is obtained.

import (
	"context"

	"github.com/dimidur/kea-prom-exporter/internal/scrape"
	"github.com/prometheus/client_golang/prometheus"
)

// cmdStatusGet is the control command this part sends.
const cmdStatusGet = "status-get"

// part is the status-get part of a scrape, reading the HA hook's payload.
type part struct{}

// NewPart returns the part of a scrape that reads the HA hook's payload from
// status-get.
func NewPart() scrape.Part { return part{} }

// Command is the control command this part sends.
func (part) Command() string { return cmdStatusGet }

// Describe sends every HA metric family.
func (part) Describe(out chan<- *prometheus.Desc) {
	for _, family := range families {
		out <- family
	}
}

// Scrape sends status-get and the HA metrics it reports. It returns the error
// if the command failed or its reply did not decode.
func (part) Scrape(ctx context.Context, statusGet scrape.BoundCommand, out chan<- prometheus.Metric) error {
	arguments, err := scrape.Send[statusArguments](ctx, statusGet)
	if err != nil {
		return err
	}
	emit(out, arguments)
	return nil
}
