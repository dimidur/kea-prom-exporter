package main

import (
	"errors"
	"flag"
	"fmt"
	"strings"
	"testing"
)

// Tests for commandline.go: reading the command line, and refusing one
// without quoting it.

func TestRunAnswersHelpAndBadFlags(t *testing.T) {
	// -h is a request, not an error, so it exits 0, and its usage counts the
	// scrape budget in the round's own commands; a command line the flag
	// package cannot parse exits 2, as Go programs conventionally do, and so
	// does a stray argument, which would otherwise silently drop every flag
	// after it. Each says what was wrong, then the usage under the name the
	// program was run as. Nothing of the arguments is quoted, since any of
	// them may be a password: split from its flag by a space, or typed where
	// a flag belongs.
	const (
		refused  = "the command line was refused; see the usage below\n"
		notAFlag = " is not a flag, and the flags stop there; quote a flag value that contains a space\n"
	)
	tests := []struct {
		name     string
		args     []string
		want     int
		wantSaid string
	}{
		{"help", []string{"-h"}, exitOK, fmt.Sprintf("budget %d of these", commandsPerScrape)},
		{"unknown flag", []string{"--" + sentinelPassword}, exitUsage, refused},
		{"a password where a flag belongs", []string{"--kea-password=abc", "-" + sentinelPassword}, exitUsage, refused},
		{"a password in a flag's name", []string{"-KEA_" + sentinelPassword + "=tail"}, exitUsage, refused},
		{"three dashes", []string{"---" + sentinelPassword}, exitUsage, refused},
		{"no name before the value", []string{"--log-level=debug", "-=" + sentinelPassword}, exitUsage, refused},
		{"a value the flag refuses", []string{"--kea-timeout=" + sentinelPassword}, exitUsage, refused},
		{"a refused value after its flag", []string{"--kea-timeout", sentinelPassword}, exitUsage, refused},
		{"a boolean flag's refused value", []string{"--version=" + sentinelPassword}, exitUsage, refused},
		{"a flag with no value", []string{"--log-level=debug", "--kea-url"}, exitUsage, refused},
		{"stray argument", []string{"--log-level=debug", "stray", "--kea-user=exporter"}, exitUsage, "argument 2" + notAFlag},
		{"a trailing stray argument", []string{"stray"}, exitUsage, "argument 1" + notAFlag},
		{"--version with a stray argument", []string{"--version", "stray"}, exitUsage, "argument 2" + notAFlag},
		{"a stray argument after --", []string{"--version", "--", "stray"}, exitUsage, "argument 3" + notAFlag},
		{"a password split from its flag", []string{"--kea-password=", sentinelPassword}, exitUsage, "argument 2" + notAFlag},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			fake := newFakeProcess(nil, nil)

			// Act
			code := receive(t, startRun(t, fake, "/usr/local/bin/kea-prom-exporter", testCase.args...), "run to exit")

			// Assert
			fake.assertExited(t, code, testCase.want)
			if !strings.Contains(fake.stderr.String(), testCase.wantSaid) {
				t.Errorf("stderr = %q, want it to say %q", fake.stderr.String(), testCase.wantSaid)
			}
			if strings.Count(fake.stderr.String(), "Usage of /usr/local/bin/kea-prom-exporter:") != 1 {
				t.Errorf("stderr = %q, want the usage once, under the program's name", fake.stderr.String())
			}
			for _, arg := range testCase.args {
				if !strings.HasPrefix(arg, "-") && strings.Contains(fake.stderr.String(), arg) {
					t.Errorf("stderr = %q, want the stray argument %q not echoed", fake.stderr.String(), arg)
				}
			}
			if holdsSecret(fake.stderr.String()) {
				t.Errorf("stderr = %q, want no argument holding the sentinel echoed", fake.stderr.String())
			}
			if fake.listened != nil {
				t.Error("the process listened although its command line was not one to serve")
			}
		})
	}
}

// refusingValue is a flag.Value that refuses every value with message.
type refusingValue struct {
	message string
}

// String reports the value the flag holds.
func (refusingValue) String() string { return "" }

// Set refuses the value with the message.
func (v refusingValue) Set(string) error { return errors.New(v.message) }

func TestARefusalDoesNotDependOnTheFlagPackagesWording(t *testing.T) {
	// The refusal never reads the flag package's error, so however that
	// error is worded, even like another kind of refusal, and whatever it
	// quotes, what the command line is told stays the same.
	messages := []string{
		"bad flag syntax: " + sentinelPassword,
		"flag needs an argument: -" + sentinelPassword,
		"a wording no Go release has used, quoting " + sentinelPassword,
	}
	for _, message := range messages {
		t.Run(message, func(t *testing.T) {
			// Arrange
			flags := flag.NewFlagSet("test", flag.ContinueOnError)
			var output strings.Builder
			flags.SetOutput(&output)
			flags.Var(refusingValue{message: message}, "setting", "")

			// Act
			code, stop := parseCommandLine(flags, []string{"--setting=" + sentinelPassword})

			// Assert
			if code != exitUsage || !stop {
				t.Errorf("parseCommandLine = %d, %v; want %d and a stop", code, stop, exitUsage)
			}
			if !strings.HasPrefix(output.String(), "the command line was refused; see the usage below\nUsage of test:") || holdsSecret(output.String()) {
				t.Errorf("output = %q, want the fixed refusal, then the usage, and no sentinel", output.String())
			}
		})
	}
}
