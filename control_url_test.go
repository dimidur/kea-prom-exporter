package main

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea"
)

// Tests for control_url.go: what makes a --kea-url value usable, with its
// credentials kept apart.

func TestAControlURLKeepsItsCredentialsApart(t *testing.T) {
	// A --kea-url value is held without its userinfo from the moment it is
	// read, its user kept and its password held as a kea.Password. Each
	// value replaces whatever the flag held before, credentials included.
	cases := []struct {
		name         string
		value        string
		want         string
		wantUser     string
		wantPassword bool
	}{
		{"user and password", "http://admin:" + sentinelPassword + "@kea.test:8001/", "http://kea.test:8001/", "admin", true},
		{"a user alone", "http://admin@kea.test:8001/", "http://kea.test:8001/", "admin", false},
		{"no userinfo", "https://kea.test/", "https://kea.test/", "", false},
		{"empty userinfo", "http://@kea.test:8001/", "http://kea.test:8001/", "", false},
		{"a scheme in capitals", "HTTP://kea.test/", "http://kea.test/", "", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			var read controlURL
			_ = read.Set("http://earlier:earlier@earlier.test/")

			// Act
			err := read.Set(testCase.value)

			// Assert
			if err != nil || read.problem != nil {
				t.Fatalf("Set: %v, problem %v; want neither", err, read.problem)
			}
			if got := read.String(); got != testCase.want || read.target.User != nil {
				t.Errorf("String() = %q, want %q without userinfo", got, testCase.want)
			}
			if read.user != testCase.wantUser || read.password.IsZero() == testCase.wantPassword {
				t.Errorf("user %q with a password %v, want %q and %v", read.user, !read.password.IsZero(), testCase.wantUser, testCase.wantPassword)
			}
		})
	}
}

func TestAControlURLThatCannotBeUsedHoldsWhyAndNothingElse(t *testing.T) {
	// A value that cannot be used is held with the reason, each a fixed
	// message naming its own cause and quoting nothing of the value, which
	// may hold a password: url.Parse's error quotes fragments of it. Nothing
	// of the value is kept, not even an opaque part, which would print the
	// credentials in it. Set never fails, so the flag package and applyEnv
	// leave the refusal to the start.
	cases := []struct {
		name  string
		value string
		want  error
	}{
		{"a bare percent in the password", "http://admin:" + sentinelPassword + "%zz@127.0.0.1:1/", errKeaURLUnparsable},
		{"a slash in the password", "http://admin:" + sentinelPassword + "/x@kea.test:8001/", errKeaURLUnparsable},
		{"no scheme", "://" + sentinelPassword, errKeaURLUnparsable},
		{"credentials read as a scheme", "exporter:" + sentinelPassword + "@kea.test:8001", errKeaURLNotHTTP},
		{"a host and port alone", "kea.test:8001", errKeaURLNotHTTP},
		{"a password pasted alone", sentinelPassword, errKeaURLNotHTTP},
		{"an opaque URL with credentials", "http:admin:" + sentinelPassword + "@kea.test", errKeaURLNotHTTP},
		{"no host", "http:///" + sentinelPassword, errKeaURLNotHTTP},
		{"another scheme", "ftp://kea.test/", errKeaURLNotHTTP},
		{"a password without a user", "http://:" + sentinelPassword + "@127.0.0.1:1/", errKeaURLPasswordWithoutUser},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			var read controlURL

			// Act
			err := read.Set(testCase.value)

			// Assert
			if err != nil || !errors.Is(read.problem, testCase.want) {
				t.Errorf("Set: %v, problem %v; want no error and %v", err, read.problem, testCase.want)
			}
			if read.String() != "" || read.user != "" || !read.password.IsZero() {
				t.Errorf("an unusable value kept %q, user %q, a password %v", read.String(), read.user, !read.password.IsZero())
			}
			if holdsSecret(read.problem.Error()) {
				t.Errorf("problem %q quotes the value", read.problem)
			}
		})
	}
}

func TestKeaSettingsRefuseAnUnusableURLWithItsProblem(t *testing.T) {
	// An unusable --kea-url stops the exporter at start with the reason Set
	// kept, from the flag or the environment alike, whatever else is set.

	// Arrange
	flags, opts := parsedOptions(t, "--kea-user=exporter", "--kea-password=kea-password")
	applyEnv(flags, envOf(map[string]string{"KEA_URL": "http://:" + sentinelPassword + "@kea.test/"}))

	// Act
	_, err := opts.keaSettings(filesOf(nil))

	// Assert
	if !errors.Is(err, errKeaURLPasswordWithoutUser) {
		t.Errorf("keaSettings error = %v, want %v", err, errKeaURLPasswordWithoutUser)
	}
}

func TestSettingsBuiltFromACredentialedURLPrintNoPassword(t *testing.T) {
	// url.Userinfo prints its password, so settings that still held the
	// URL's credentials would show them wherever they are printed or
	// logged; the password is held as a kea.Password from the moment the
	// flag is read, and the URL keeps none.

	// Arrange
	_, opts := parsedOptions(t, "--kea-url=http://admin:"+sentinelPassword+"@kea.test:8001/")
	settings, err := opts.keaSettings(filesOf(nil))
	if err != nil {
		t.Fatalf("keaSettings: %v", err)
	}

	// Act
	var printed []string
	for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
		printed = append(printed, fmt.Sprintf(verb, settings), fmt.Sprintf(verb, kea.NewClient(settings, nil)))
	}
	var logged bytes.Buffer
	slog.New(slog.NewJSONHandler(&logged, nil)).Info("settings", "settings", settings)
	slog.New(slog.NewTextHandler(&logged, nil)).Info("settings", "settings", settings)

	// Assert
	for _, text := range append(printed, logged.String()) {
		if holdsSecret(text) {
			t.Errorf("printed %q, want no password in it", text)
		}
	}
}
