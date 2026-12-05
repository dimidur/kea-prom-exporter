package scrapetest

// What a collector under test reports on itself to: a logger the test
// chooses (logs.go), and a clock it controls.
//
// One reason to change: what a test needs to control in a collector's
// report on itself.

import (
	"log/slog"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/scrape"
)

// Report is how a collector under test reports on itself: to logger, by a
// clock that never moves.
func Report(logger *slog.Logger) scrape.SelfReport {
	return scrape.SelfReport{Log: logger, Now: (&Clock{}).Now}
}

// Clock is a clock that moves only when told to.
type Clock struct{ current time.Time }

// ClockAt is a clock that reads at until it is told to move.
func ClockAt(at time.Time) *Clock { return &Clock{current: at} }

// Now is the clock's current time.
func (c *Clock) Now() time.Time { return c.current }

// Advance moves the clock on by step.
func (c *Clock) Advance(step time.Duration) { c.current = c.current.Add(step) }
