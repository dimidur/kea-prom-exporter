package main

// Where the Kea credential comes from, and which source wins.
//
// One reason to change: the sources of the Kea credential and their
// precedence.

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/dimidur/kea-prom-exporter/internal/kea"
)

// errUserWithoutPassword refuses a Kea user that no source gives a password.
var errUserWithoutPassword = errors.New("a Kea user is set, by --kea-user or in --kea-url, but no password was provided; use --kea-password-file or --kea-password")

// credentials returns the user and password the options give for Kea, with
// readFile reading the password file. --kea-user replaces the URL's user and
// password both, and takes its password from --kea-password-file, else
// --kea-password. A user given only in --kea-url takes its password from
// --kea-password-file, else --kea-password, else the URL. A user left
// without a password is errUserWithoutPassword.
func (o *options) credentials(readFile func(string) ([]byte, error)) (string, kea.Password, error) {
	password, err := loadPassword(readFile, o.keaPasswordFile, o.keaPassword)
	if err != nil {
		return "", kea.Password{}, err
	}
	user := o.keaUser
	if user == "" {
		user = o.keaURL.user
		if password.IsZero() {
			password = o.keaURL.password
		}
	}
	if user != "" && password.IsZero() {
		return "", kea.Password{}, errUserWithoutPassword
	}
	return user, password, nil
}

// loadPassword returns the password from file when one is named, read with
// readFile, and inline otherwise. A read failure names the flag and its
// cause, never the file: the path of an *fs.PathError is dropped and its
// cause kept, which errors.Is still matches, and any other error is kept
// whole.
func loadPassword(readFile func(string) ([]byte, error), file passwordFile, inline kea.Password) (kea.Password, error) {
	if file.IsZero() {
		return inline, nil
	}
	contents, err := readFile(file.path())
	if err != nil {
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			err = pathErr.Err
		}
		return kea.Password{}, fmt.Errorf("read --kea-password-file: %w", err)
	}
	return kea.NewPassword(passwordInFile(contents)), nil
}

// passwordInFile is the password a file's contents hold: all of them but the
// line ending an editor or echo leaves behind. Spaces are part of it.
func passwordInFile(contents []byte) string {
	return strings.TrimRight(string(contents), "\n\r")
}
