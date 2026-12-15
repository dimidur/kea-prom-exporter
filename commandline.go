package main

// Reading the command line, and refusing one without quoting any of it.
//
// One reason to change: what a refused command line is told.

import (
	"errors"
	"flag"
	"fmt"
	"io"
)

// parseCommandLine parses args into flags, and reports whether the process
// stops there and with which exit code. -h is answered with the usage. A
// command line the flag package refuses is answered with a fixed refusal,
// and one with an argument after the flags with that argument's position,
// each followed by the usage, all on the flags' output. No argument is
// quoted, since any of them may be a password: the flag package's own
// errors quote them, so it parses with its output discarded, and its error
// is not read.
func parseCommandLine(flags *flag.FlagSet, args []string) (code int, stop bool) {
	output := flags.Output()
	flags.SetOutput(io.Discard)
	err := flags.Parse(args)
	flags.SetOutput(output)
	switch {
	case errors.Is(err, flag.ErrHelp):
		flags.Usage()
		return exitOK, true
	case err != nil:
		fmt.Fprintln(output, "the command line was refused; see the usage below")
	case flags.NArg() > 0:
		// The flag package stops at the first argument that is not a flag,
		// silently dropping every flag after it, and an unquoted value with
		// a space in it lands here.
		position := len(args) - flags.NArg() + 1
		fmt.Fprintf(output, "argument %d is not a flag, and the flags stop there; quote a flag value that contains a space\n", position)
	default:
		return exitOK, false
	}
	flags.Usage()
	return exitUsage, true
}
