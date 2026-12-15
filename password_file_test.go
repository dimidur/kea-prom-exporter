package main

import (
	"fmt"
	"log/slog"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/redact"
)

// Tests for password_file.go: the password file's path, held so that it
// cannot be printed. How the marker shows under each verb and handler is
// redact's to pin; these pin what a passwordFile adds: that it shows the
// marker it embeds, and that its own field layout keeps the path out of
// sight where fmt does not call its methods.

// pathHolder holds a passwordFile in a field fmt cannot call methods on.
type pathHolder struct {
	file passwordFile
}

func TestAPasswordFileShowsTheMarkerItEmbeds(t *testing.T) {
	// Where a secret is kept is sensitive too, and the path may be the
	// password itself, so a passwordFile prints and logs as the
	// redact.Marker it embeds, never as its path.

	// Arrange
	file := newPasswordFile("/run/secrets/" + sentinelPassword)
	logger, records := logtest.CapturingLogger(slog.LevelInfo)

	// Act
	printed := fmt.Sprint(file)
	logger.Info("probe", "file", file)

	// Assert
	if printed != fmt.Sprint(redact.Marker{}) || holdsSecret(printed) {
		t.Errorf("Sprint(file) = %q, want the marker's %q", printed, fmt.Sprint(redact.Marker{}))
	}
	if !records.Has(slog.LevelInfo, "probe", slog.Attr{Key: "file", Value: redact.Marker{}.LogValue()}) {
		t.Errorf("records = %+v, want the file logged as the marker", records.All())
	}
}

func TestWhatHoldsAPasswordFileDoesNotShowItsPath(t *testing.T) {
	// Where fmt does not call a passwordFile's methods, for %p and for a
	// field it cannot reach methods through, the path is behind a pointer and
	// only an address shows.
	file := newPasswordFile("/run/secrets/" + sentinelPassword)
	cases := []struct {
		verb  string
		value any
	}{
		{"%p", file},
		{"%v", pathHolder{file: file}},
		{"%+v", pathHolder{file: file}},
	}
	for _, testCase := range cases {
		t.Run(testCase.verb, func(t *testing.T) {
			// Arrange
			verb, value := testCase.verb, testCase.value

			// Act
			printed := fmt.Sprintf(verb, value)

			// Assert
			if holdsSecret(printed) {
				t.Errorf("Sprintf(%q) = %q, want no path in it", verb, printed)
			}
		})
	}
}

func TestOnlyAnEmptyPathNamesNoFile(t *testing.T) {
	// The empty path is how no --kea-password-file reads, and it names no
	// file; any other path names one and is given back unchanged to read.

	// Arrange
	empty, named := newPasswordFile(""), newPasswordFile("/run/secrets/kea")

	// Act
	emptyIsZero, emptyPath := empty.IsZero(), empty.path()
	namedIsZero, namedPath := named.IsZero(), named.path()

	// Assert
	if !emptyIsZero || emptyPath != "" || namedIsZero || namedPath != "/run/secrets/kea" {
		t.Errorf("empty: zero %v, path %q; named: zero %v, path %q; want true, \"\", false, /run/secrets/kea",
			emptyIsZero, emptyPath, namedIsZero, namedPath)
	}
}
