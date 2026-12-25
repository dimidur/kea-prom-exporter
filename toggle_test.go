package main

import (
	"errors"
	"flag"
	"io"
	"testing"
)

// Tests for toggle.go: what a yes-or-no flag holds, and how it refuses a
// value that does not parse.

func TestAToggleHoldsWhatParses(t *testing.T) {
	// The value parsed is the one held, and the one String prints for
	// --help and for a problem that names the value kept; the spellings
	// strconv.ParseBool takes are taken, as an environment variable set to
	// 1 or TRUE means yes as much as true does.
	tests := []struct {
		name      string
		value     string
		want      bool
		wantPrint string
	}{
		{"true", "true", true, "true"},
		{"1", "1", true, "true"},
		{"TRUE", "TRUE", true, "true"},
		{"false", "false", false, "false"},
		{"0", "0", false, "false"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			held := toggle(!testCase.want)

			// Act
			err := held.Set(testCase.value)

			// Assert
			if err != nil {
				t.Fatalf("Set(%q) = %v, want nil", testCase.value, err)
			}
			if bool(held) != testCase.want || held.String() != testCase.wantPrint {
				t.Errorf("held %v, printed %q; want %v, %q", bool(held), held.String(), testCase.want, testCase.wantPrint)
			}
		})
	}
}

func TestAToggleRefusesWhatDoesNotParseWithoutQuotingIt(t *testing.T) {
	// A value that is not a yes or a no is refused, the value held is kept,
	// which the flag package's own bool flag does not do, and the refusal
	// does not quote the value, which may be a password set in the wrong
	// variable. Both values held are kept, so keeping cannot pass by chance.
	tests := []struct {
		name  string
		held  bool
		value string
	}{
		{"a password, true held", true, sentinelPassword},
		{"a password, false held", false, sentinelPassword},
		{"yes, true held", true, "yes"},
		{"an empty value, true held", true, ""},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			held := toggle(testCase.held)

			// Act
			err := held.Set(testCase.value)

			// Assert
			if !errors.Is(err, errNotABoolean) {
				t.Errorf("Set = %v, want errNotABoolean", err)
			}
			if err != nil && holdsSecret(err.Error()) {
				t.Errorf("Set = %v, which quotes the value refused", err)
			}
			if bool(held) != testCase.held {
				t.Errorf("held %v, want %v kept", bool(held), testCase.held)
			}
		})
	}
}

func TestAToggleGivenAloneIsTrue(t *testing.T) {
	// A yes-or-no flag is turned on by its name alone, --subnet-info, as the
	// flag package's own bool flags are; without that the flag would take
	// the next argument as its value.

	// Arrange
	flags := flag.NewFlagSet("test", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	held := toggle(false)
	flags.Var(&held, "on", "")

	// Act
	err := flags.Parse([]string{"--on", "next"})

	// Assert
	if err != nil || !bool(held) {
		t.Errorf("parsing --on alone = %v, held %v; want nil, true", err, bool(held))
	}
	if args := flags.Args(); len(args) != 1 || args[0] != "next" {
		t.Errorf("arguments left %q, want the next one, not taken as the value", args)
	}
}
