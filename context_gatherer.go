package main

// Gathering metric families under a context: what that is, a registry that
// needs none as one, and several gathered as one.
//
// One reason to change: how metrics are gathered under a context.

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// contextGatherer gathers metric families under a context, whose deadline
// bounds how long that may take.
type contextGatherer interface {
	Gather(ctx context.Context) ([]*dto.MetricFamily, error)
}

// immediateGatherer is a prometheus.Gatherer that waits for nothing, such as
// a registry of the process's own metrics, as a contextGatherer.
type immediateGatherer struct{ prometheus.Gatherer }

// Gather gathers without regard to its context.
func (g immediateGatherer) Gather(context.Context) ([]*dto.MetricFamily, error) {
	return g.Gatherer.Gather()
}

// jointGatherer is several contextGatherers as one.
type jointGatherer []contextGatherer

// Gather gathers each member in turn under ctx and returns their families
// merged and sorted, as prometheus.Gatherers does: what the members that
// succeed gathered is returned beside the errors of those that fail, and two
// samples with the same name and labels are an error.
func (g jointGatherer) Gather(ctx context.Context) ([]*dto.MetricFamily, error) {
	members := make(prometheus.Gatherers, 0, len(g))
	for _, member := range g {
		members = append(members, prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) { return member.Gather(ctx) }))
	}
	return members.Gather()
}
