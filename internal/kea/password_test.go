package kea

import (
	"fmt"
	"log/slog"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/redact"
)

// Tests for password.go: a password that cannot be printed. How the marker
// shows under each verb and handler is redact's to pin; these pin what a
// Password adds: that it shows the marker it embeds, and that its own field
// layout, and the settings and client that hold it, keep the value out of
// sight where fmt does not call its methods.

// sentinel is a password value no output may contain.
const sentinel = "SENTINEL-hunter2"

// holder holds a password in a field fmt cannot call methods on.
type holder struct {
	secret Password
}

// leaks reports whether text gives the sentinel away, alone or in the token
// that sends it.
func leaks(text string) bool {
	return keatest.HoldsCredential(text, "exporter", sentinel)
}

func TestAPasswordShowsTheMarkerItEmbeds(t *testing.T) {
	// A Password prints and logs as the redact.Marker it embeds, never as
	// its value.

	// Arrange
	password := NewPassword(sentinel)
	logger, records := logtest.CapturingLogger(slog.LevelInfo)

	// Act
	printed := fmt.Sprint(password)
	logger.Info("probe", "password", password)

	// Assert
	if printed != fmt.Sprint(redact.Marker{}) || leaks(printed) {
		t.Errorf("Sprint(password) = %q, want the marker's %q", printed, fmt.Sprint(redact.Marker{}))
	}
	if !records.Has(slog.LevelInfo, "probe", slog.Attr{Key: "password", Value: redact.Marker{}.LogValue()}) {
		t.Errorf("records = %+v, want the password logged as the marker", records.All())
	}
}

func TestWhatHoldsAPasswordDoesNotShowIt(t *testing.T) {
	// Where fmt does not call a Password's methods, for %p and for a field
	// it cannot reach methods through, the value is behind a pointer and only
	// an address shows; the settings and client that hold a password show
	// none of it either.
	password := NewPassword(sentinel)
	settings := Settings{URL: keaExample, User: "exporter", Password: password}
	cases := []struct {
		name  string
		verb  string
		value any
	}{
		{"%p", "%p", password},
		{"an unexported field, %v", "%v", holder{secret: password}},
		{"an unexported field, %+v", "%+v", holder{secret: password}},
		{"settings, %+v", "%+v", settings},
		{"a client, %+v", "%+v", NewClient(settings, nil)},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			verb, value := testCase.verb, testCase.value

			// Act
			printed := fmt.Sprintf(verb, value)

			// Assert
			if leaks(printed) {
				t.Errorf("Sprintf(%q) = %q, want no password in it", verb, printed)
			}
		})
	}
}

func TestRevealGivesThePasswordsValue(t *testing.T) {
	// The value printing hides is the one Kea must be sent, and the empty
	// password is the empty string.
	cases := []struct {
		name  string
		value string
	}{
		{"a password", sentinel},
		{"the empty password", ""},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			password := NewPassword(testCase.value)

			// Act
			revealed := password.reveal()

			// Assert
			if revealed != testCase.value {
				t.Errorf("reveal() = %q, want %q", revealed, testCase.value)
			}
		})
	}
}

func TestOnlyTheEmptyPasswordIsZero(t *testing.T) {
	// A caller tells an unset password by IsZero, since printing one shows
	// only the marker; the zero Password and NewPassword("") are both zero.

	// Arrange
	empty, zero, set := NewPassword(""), Password{}, NewPassword(sentinel)

	// Act
	emptyIs, zeroIs, setIs := empty.IsZero(), zero.IsZero(), set.IsZero()

	// Assert
	if !emptyIs || !zeroIs || setIs {
		t.Errorf("IsZero() = %v for NewPassword(\"\"), %v for the zero Password, %v for a set one; want true, true, false",
			emptyIs, zeroIs, setIs)
	}
}
