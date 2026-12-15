package main

// Reading a duration flag value, and refusing one that does not parse
// without changing the duration held.
//
// One reason to change: what a duration flag accepts and how it refuses the
// rest.

import (
	"errors"
	"time"
)

// errNotADuration is why a value is not a duration. It does not quote the
// value, as time.ParseDuration's error does, since an environment variable
// set by mistake may hold a password.
var errNotADuration = errors.New("not a duration")

// duration is a time.Duration flag value. A value that does not parse
// leaves the duration it holds unchanged, which the flag package's own
// duration flag does not: it zeroes it.
type duration time.Duration

// Set holds value parsed as a time.Duration, such as 5s or 1m30s, and
// refuses anything else with errNotADuration, keeping the duration it held.
func (d *duration) Set(value string) error {
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return errNotADuration
	}
	*d = duration(parsed)
	return nil
}

// String is the duration held, as time.Duration formats it.
func (d *duration) String() string {
	return time.Duration(*d).String()
}
