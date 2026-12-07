// Package clocktest provides clocks that move only when told to.
package clocktest

// A clock that moves only when told to.
//
// One reason to change: how the clock is set or moved.

import "time"

// Clock is a clock that moves only when told to. Its zero value reads the
// zero time.
type Clock struct{ current time.Time }

// At returns a clock that reads at until it is told to move.
func At(at time.Time) *Clock { return &Clock{current: at} }

// Now is the clock's current time.
func (c *Clock) Now() time.Time { return c.current }

// Advance moves the clock on by step.
func (c *Clock) Advance(step time.Duration) { c.current = c.current.Add(step) }

// Stopped reads the zero time, always: a clock that never moves.
func Stopped() time.Time { return time.Time{} }
