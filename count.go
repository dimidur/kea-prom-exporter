package main

// Reading a count flag value, and refusing one that does not parse without
// changing the count held.
//
// One reason to change: what a count flag accepts and how it refuses the
// rest.

import (
	"errors"
	"strconv"
)

// errNotACount is why a value is not a count. It does not quote the value,
// as strconv's error does, since an environment variable set by mistake may
// hold a password.
var errNotACount = errors.New("not a whole number from 0 to 4294967295")

// count is a uint32 flag value. A value that does not parse leaves the count
// it holds unchanged, which the flag package's own numeric flags do not:
// they zero it.
type count uint32

// Set holds value parsed as a decimal whole number from 0 to 4294967295, and
// refuses anything else with errNotACount, keeping the count it held.
func (c *count) Set(value string) error {
	parsed, err := strconv.ParseUint(value, 10, 32)
	if err != nil {
		return errNotACount
	}
	*c = count(parsed)
	return nil
}

// String is the count held, in decimal.
func (c *count) String() string {
	return strconv.FormatUint(uint64(*c), 10)
}
