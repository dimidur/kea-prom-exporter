package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for credentials.go: where the Kea credential comes from, and which
// source wins.

// sentinelPassword is a secret, or the location of one, that no log record,
// error or usage output may contain.
const sentinelPassword = "SENTINEL-hunter2"

// holdsSecret reports whether text gives sentinelPassword away, alone or in
// any part of the basic auth token that sends it for a user the tests
// configure, the sentinel itself included.
func holdsSecret(text string) bool {
	return slices.ContainsFunc([]string{"admin", "exporter", sentinelPassword}, func(user string) bool {
		return keatest.HoldsCredential(text, user, sentinelPassword)
	})
}

func TestTheCredentialsComeFromTheSourceThatWins(t *testing.T) {
	// --kea-user replaces the URL's user and password as a pair, and takes
	// its password from the file, else the inline flag. A user given only in
	// the URL takes its password from the file, else the inline flag, else
	// the URL. A user no source gives a password is refused rather than sent
	// with an empty one, which Kea would answer with a 401 that names
	// nothing.
	const (
		urlPair = "--kea-url=http://admin:url-password@kea.test:8001/"
		urlUser = "--kea-url=http://admin@kea.test:8001/"
		file    = "--kea-password-file=/run/secrets/kea"
		inline  = "--kea-password=inline"
		user    = "--kea-user=exporter"
	)
	tests := []struct {
		name       string
		args       []string
		wantUser   string
		wantSource string // "file", "inline", "url" or "" for none
		wantErr    error
	}{
		{name: "the URL's pair", args: []string{urlPair}, wantUser: "admin", wantSource: "url"},
		{name: "--kea-password over the URL's password", args: []string{urlPair, inline}, wantUser: "admin", wantSource: "inline"},
		{name: "the file over the URL's password", args: []string{urlPair, file}, wantUser: "admin", wantSource: "file"},
		{name: "the file over --kea-password", args: []string{urlPair, file, inline}, wantUser: "admin", wantSource: "file"},
		{name: "a user in the URL with --kea-password", args: []string{urlUser, inline}, wantUser: "admin", wantSource: "inline"},
		{name: "--kea-user with --kea-password", args: []string{urlPair, user, inline}, wantUser: "exporter", wantSource: "inline"},
		{name: "--kea-user with the file", args: []string{user, file}, wantUser: "exporter", wantSource: "file"},
		{name: "--kea-user does not take the URL's password", args: []string{urlPair, user}, wantErr: errUserWithoutPassword},
		{name: "a user in the URL alone", args: []string{urlUser}, wantErr: errUserWithoutPassword},
		{name: "no user, a password", args: []string{inline}, wantSource: "inline"},
		{name: "nothing", wantSource: ""},
		{name: "a file that cannot be read", args: []string{urlPair, "--kea-password-file=/run/secrets/absent"}, wantErr: fs.ErrNotExist},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			_, opts := parsedOptions(t, testCase.args...)
			readFile := filesOf(map[string]string{"/run/secrets/kea": "from-file\n"})

			// Act
			gotUser, password, err := opts.credentials(readFile)

			// Assert
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("credentials error = %v, want %v", err, testCase.wantErr)
			}
			source := ""
			switch {
			case password.IsZero():
			case password == opts.keaPassword:
				source = "inline"
			case password == opts.keaURL.password:
				source = "url"
			default:
				source = "file"
			}
			if gotUser != testCase.wantUser || source != testCase.wantSource {
				t.Errorf("credentials = user %q with the %q password, want %q with the %q one", gotUser, source, testCase.wantUser, testCase.wantSource)
			}
		})
	}
}

func TestSecretTrimsOnlyTrailingNewlines(t *testing.T) {
	// TrimSpace would eat a password that legitimately ends in a space, and
	// the result would be an authentication failure with no explanation.
	// Only the newline an editor or `echo` leaves behind may go.
	cases := []struct {
		name     string
		contents string
		want     string
	}{
		{"trailing newline", "kea-password\n", "kea-password"},
		{"crlf", "kea-password\r\n", "kea-password"},
		{"no trailing newline", "kea-password", "kea-password"},
		{"a trailing space is part of the password", "kea-password \n", "kea-password "},
		{"a leading space is part of the password", " kea-password\n", " kea-password"},
		{"internal whitespace survives", "kea password\n", "kea password"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			contents := []byte(testCase.contents)

			// Act
			got := passwordInFile(contents)

			// Assert
			if got != testCase.want {
				t.Errorf("passwordInFile(%q) = %q, want %q", testCase.contents, got, testCase.want)
			}
		})
	}
}

func TestAnUnreadablePasswordFileIsNamedByItsFlagNeverItsPath(t *testing.T) {
	// The path of a secret maps it for anyone who reads the logs, and a
	// deployment that puts the password itself where its path belongs would
	// see it logged. So a read failure names the flag and the cause, which
	// errors.Is still matches, and never the path.
	missing := filepath.Join(t.TempDir(), sentinelPassword)
	cases := []struct {
		name     string
		readFile func(string) ([]byte, error)
		file     string
		want     error
	}{
		{"a missing file, as os.ReadFile reports it", os.ReadFile, missing, fs.ErrNotExist},
		{"a missing file, as the fake reports it", filesOf(nil), "/run/secrets/" + sentinelPassword, fs.ErrNotExist},
		{"the password where its path belongs", filesOf(nil), sentinelPassword, fs.ErrNotExist},
		{"a file it may not read", func(name string) ([]byte, error) {
			return nil, &fs.PathError{Op: "open", Path: name, Err: syscall.EACCES}
		}, "/run/secrets/" + sentinelPassword, fs.ErrPermission},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			file := newPasswordFile(testCase.file)

			// Act
			_, err := loadPassword(testCase.readFile, file, kea.Password{})

			// Assert
			if !errors.Is(err, testCase.want) {
				t.Errorf("error = %v, want it to match %v", err, testCase.want)
			}
			if err == nil || !strings.HasPrefix(err.Error(), "read --kea-password-file: ") || holdsSecret(err.Error()) {
				t.Errorf("error = %v, want it to name the flag and the cause, and not the path", err)
			}
		})
	}
}

func TestAPasswordFileErrorWithoutAPathIsKeptWhole(t *testing.T) {
	// A read error that is not an *fs.PathError has no path field to drop,
	// so it is reported as it came, still matched by errors.Is.

	// Arrange
	busy := errors.New("device busy")
	readFile := func(string) ([]byte, error) { return nil, busy }

	// Act
	_, err := loadPassword(readFile, newPasswordFile("/run/secrets/kea"), kea.Password{})

	// Assert
	if !errors.Is(err, busy) || err.Error() != "read --kea-password-file: device busy" {
		t.Errorf("error = %v, want the flag and the cause as it came", err)
	}
}
