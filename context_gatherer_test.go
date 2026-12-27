package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// Tests for context_gatherer.go: a registry gathered under a context, and
// several gatherers gathered as one.

// gaugeOf returns the families of one gauge called name with the given value.
func gaugeOf(t *testing.T, name string, value float64) []*dto.MetricFamily {
	t.Helper()
	gauge := prometheus.NewGauge(prometheus.GaugeOpts{Name: name, Help: "A gauge of a test."})
	gauge.Set(value)
	return promtest.Gather(t, gauge)
}

// failingGatherer is a contextGatherer that gathers families and fails with
// err.
type failingGatherer struct {
	families []*dto.MetricFamily
	err      error
}

// Gather returns the families and the error.
func (g failingGatherer) Gather(context.Context) ([]*dto.MetricFamily, error) {
	return g.families, g.err
}

func TestARegistryIsGatheredWhateverItsContext(t *testing.T) {
	// The process's own metrics wait for nothing, so they are shown in a
	// scrape whose time has run out, where they are most needed.

	// Arrange
	done, cancel := context.WithCancel(t.Context())
	cancel()
	gatherer := immediateGatherer{newRegistry(runtimeProbe())}

	// Act
	families, err := gatherer.Gather(done)

	// Assert
	if err != nil || promtest.FamilySize(families, "runtime_probe") != 1 {
		t.Errorf("Gather = %v, %v; want the registry's runtime_probe", families, err)
	}
}

func TestEveryJointMemberIsGatheredUnderTheContextGiven(t *testing.T) {
	// A member that did not get the scrape's deadline would run past it, and
	// a member left out is a whole set of metrics that silently disappears.

	// Arrange
	deadline := time.Now().Add(time.Hour)
	ctx, cancel := context.WithDeadline(t.Context(), deadline)
	defer cancel()
	first := &deadlineGatherer{families: gaugeOf(t, "first", 1)}
	second := &deadlineGatherer{families: gaugeOf(t, "second", 2)}

	// Act
	families, err := jointGatherer{first, second}.Gather(ctx)

	// Assert
	if err != nil {
		t.Fatalf("Gather: %v", err)
	}
	if got := promtest.SumOf(families, "first"); got != 1 {
		t.Errorf("first = %v, want 1", got)
	}
	if got := promtest.SumOf(families, "second"); got != 2 {
		t.Errorf("second = %v, want 2", got)
	}
	if !first.deadline.Equal(deadline) || !second.deadline.Equal(deadline) {
		t.Errorf("gathered under deadlines %v and %v, want %v for both", first.deadline, second.deadline, deadline)
	}
}

func TestTheSameSampleFromTwoJointMembersIsAnErrorAndKeptOnce(t *testing.T) {
	// Members that overlap are a mistake in how the exporter is put together,
	// and one series given twice leaves open which value counts, so the
	// gather reports it rather than serve both.

	// Arrange
	gatherer := jointGatherer{
		&deadlineGatherer{families: gaugeOf(t, "shared", 1)},
		&deadlineGatherer{families: gaugeOf(t, "shared", 1)},
	}

	// Act
	families, err := gatherer.Gather(t.Context())

	// Assert
	if err == nil {
		t.Error("Gather reported no error for a sample given twice")
	}
	if got := promtest.FamilySize(families, "shared"); got != 1 {
		t.Errorf("Gather returned %d samples of shared, want 1", got)
	}
}

func TestAJointMemberThatFailsHidesNoOtherAndIsReported(t *testing.T) {
	// The failure must reach the handler, which answers 500 for it, and what
	// the others gathered must not be lost with it.

	// Arrange
	failure := errors.New("gathering failed")
	gatherer := jointGatherer{
		failingGatherer{families: gaugeOf(t, "partial", 1), err: failure},
		&deadlineGatherer{families: gaugeOf(t, "whole", 2)},
	}

	// Act
	families, err := gatherer.Gather(t.Context())

	// Assert
	if !errors.Is(err, failure) {
		t.Errorf("Gather error = %v, want %v", err, failure)
	}
	for _, name := range []string{"partial", "whole"} {
		if promtest.FamilySize(families, name) != 1 {
			t.Errorf("Gather returned no %s", name)
		}
	}
}
