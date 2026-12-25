package main

// Reading a yes-or-no flag value, and refusing one that does not parse
// without changing the value held.
//
// One reason to change: what a yes-or-no flag accepts and how it refuses
// the rest.

import (
	"errors"
	"strconv"
)

// errNotABoolean is why a value is not a yes or a no. It does not quote the
// value, as strconv's error does, since an environment variable set by
// mistake may hold a password.
var errNotABoolean = errors.New("not true or false")

// toggle is a yes-or-no flag value, true when the flag is given alone. A
// value that does not parse leaves the value held unchanged, which the flag
// package's own bool flag does not: it sets it to false.
type toggle bool

// Set holds value parsed as strconv.ParseBool parses it, and refuses
// anything else with errNotABoolean, keeping the value held.
func (t *toggle) Set(value string) error {
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return errNotABoolean
	}
	*t = toggle(parsed)
	return nil
}

// String is the value held: true or false.
func (t *toggle) String() string { return strconv.FormatBool(bool(*t)) }

// IsBoolFlag makes the flag true when given without a value.
func (t *toggle) IsBoolFlag() bool { return true }
