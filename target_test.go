package main

import (
	"errors"
	"io/fs"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/kea"
)

// Tests for target.go: what a target may be called, and which entries make
// the settings of a Kea client.

func TestATargetsNameCanHoldNoURLAndNoCredentials(t *testing.T) {
	// A target's name is logged and shown as an instance, so nothing that
	// holds an address or a password may pass for one.
	tests := []struct {
		name string
		text string
		want error
	}{
		{"letters and digits", "kea1", nil},
		{"a host name", "Kea-1.example_net", nil},
		{"a digit first", "1", nil},
		{"empty", "", errTargetName},
		{"a dot first", ".kea1", errTargetName},
		{"a dash first", "-kea1", errTargetName},
		{"a URL", "http://kea1.test/", errTargetName},
		{"credentials", "exporter:" + sentinelPassword + "@kea1", errTargetName},
		{"a port", "kea1:8001", errTargetName},
		{"a space", "kea 1", errTargetName},
		{"a line break at the end", "kea1\n", errTargetName},
		{"a letter outside ASCII", "k\u00e9a", errTargetName},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			text := testCase.text

			// Act
			name, err := newTargetName(text)

			// Assert
			if !errors.Is(err, testCase.want) {
				t.Errorf("newTargetName(%q) = %v, want %v", text, err, testCase.want)
			}
			if testCase.want == nil && string(name) != testCase.text {
				t.Errorf("name = %q, want %q", name, testCase.text)
			}
		})
	}
}

// parsedControlURL is value read as a control socket's URL, failing the test
// if it cannot be used.
func parsedControlURL(t *testing.T, value string) controlURL {
	t.Helper()
	var read controlURL
	if err := errors.Join(read.Set(value), read.problem); err != nil {
		t.Fatalf("%s cannot be used: %v", value, err)
	}
	return read
}

// entryOf returns a targetEntry read from a URL, a user and a password file's
// path, each left out when empty.
func entryOf(url, user, passwordFile string) targetEntry {
	entry := targetEntry{User: user, PasswordFile: newSecretPath(passwordFile)}
	if url != "" {
		_ = entry.URL.Set(url)
	}
	return entry
}

func TestAnEntryMakesTheSettingsOfItsKeasClient(t *testing.T) {
	// The settings are all the client knows of its Kea: a value lost here is
	// a command sent to the wrong place, or without its password.
	const passwordFile = "/run/secrets/kea1"
	kea1 := parsedControlURL(t, "https://kea1.test:8001/")
	tests := []struct {
		name  string
		entry targetEntry
		want  kea.Settings
	}{
		{
			"with credentials", entryOf("https://kea1.test:8001/", "exporter", passwordFile),
			kea.Settings{URL: kea1.target, User: "exporter", Service: "dhcp4", Timeout: 3 * time.Second},
		},
		{
			"without", entryOf("https://kea1.test:8001/", "", ""),
			kea.Settings{URL: kea1.target, Service: "dhcp4", Timeout: 3 * time.Second},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			readFile := filesOf(map[string]string{passwordFile: sentinelPassword + "\n"})

			// Act
			settings, err := testCase.entry.settings(readFile, 3*time.Second)

			// Assert
			if err != nil {
				t.Fatalf("settings: %v", err)
			}
			if settings.Password.IsZero() != (testCase.want.User == "") {
				t.Errorf("a password held %v for user %q", !settings.Password.IsZero(), testCase.want.User)
			}
			// Which password it is shows on the wire (endpoints_test.go).
			settings.Password = kea.Password{}
			if settings != testCase.want {
				t.Errorf("settings = %+v, want %+v", settings, testCase.want)
			}
		})
	}
}

func TestAnEntryThatCannotBeUsedIsRefusedWithoutQuotingIt(t *testing.T) {
	// Each refusal is a mistake a scrape would show only as a Kea that is
	// down, or as a password sent nowhere. None quotes the entry, which may
	// hold a password or say where one is.
	const url, file = "http://kea1.test:8001/", "/run/secrets/kea1"
	tests := []struct {
		name  string
		entry targetEntry
		is    error
		want  string
	}{
		{"no URL", entryOf("", "exporter", file), errTargetWithoutURL, "url is missing"},
		{
			"a URL that is not one", entryOf(sentinelPassword, "exporter", file), errURLNotHTTP,
			"url is not an absolute http or https URL with a host",
		},
		{
			"credentials in the URL", entryOf("http://admin:"+sentinelPassword+"@kea1.test/", "", ""), errTargetURLCredentials,
			"url holds credentials; set user and password_file instead",
		},
		{
			"a user alone in the URL", entryOf("http://"+sentinelPassword+"@kea1.test/", "", ""), errTargetURLCredentials,
			"url holds credentials; set user and password_file instead",
		},
		{"a user without a password file", entryOf(url, sentinelPassword, ""), errTargetUserWithoutPassword, "user is set without password_file"},
		{"a password file without a user", entryOf(url, "", "/"+sentinelPassword), errTargetPasswordWithoutUser, "password_file is set without user"},
		{
			"a password file that is not there", entryOf(url, "exporter", "/run/secrets/"+sentinelPassword), fs.ErrNotExist,
			"read password_file: file does not exist",
		},
		{"an empty password file", entryOf(url, "exporter", "/run/secrets/empty"), errTargetEmptyPassword, "password_file holds no password"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			readFile := filesOf(map[string]string{file: "kea-password\n", "/run/secrets/empty": "\n"})

			// Act
			_, err := testCase.entry.settings(readFile, time.Second)

			// Assert
			if !errors.Is(err, testCase.is) || err.Error() != testCase.want {
				t.Errorf("settings failed with %v, want %s", err, testCase.want)
			}
		})
	}
}
