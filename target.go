package main

// One Kea of several: the name it goes by, what its entry in a targets file
// holds, and the client settings an entry makes.
//
// One reason to change: what a target may be called or hold.

import (
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/kea"
)

// target is a Kea and the name it goes by.
type target struct {
	name     targetName
	settings kea.Settings
}

// targetName is the name of a target. It can hold no URL and no credentials
// of one, since it has none of ":", "/" and "@", so it is safe to log.
type targetName string

// targetNameForm is the form of every target's name.
var targetNameForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// errTargetName refuses a name that is not of targetNameForm, without quoting
// it: a URL or a password may be pasted where a name belongs.
var errTargetName = errors.New("a target's name must start with a letter or digit and hold only letters, digits, '.', '_' and '-'")

// newTargetName returns text as a target's name, or errTargetName.
func newTargetName(text string) (targetName, error) {
	if !targetNameForm.MatchString(text) {
		return "", errTargetName
	}
	return targetName(text), nil
}

// targetEntry is what a targets file holds for one target.
type targetEntry struct {
	URL          controlURL `yaml:"url"`
	User         string     `yaml:"user"`
	PasswordFile secretPath `yaml:"password_file"`
}

// Why a target's entry cannot be used, each worded to follow the target's
// name. None quotes the entry.
var (
	errTargetWithoutURL          = errors.New("url is missing")
	errTargetURLCredentials      = errors.New("url holds credentials; set user and password_file instead")
	errTargetUserWithoutPassword = errors.New("user is set without password_file")
	errTargetPasswordWithoutUser = errors.New("password_file is set without user")
	errTargetEmptyPassword       = errors.New("password_file holds no password")
)

// settings returns the settings of a client of the entry's Kea, each of whose
// commands may take timeout, with readFile reading the password file. An
// entry that cannot be used is refused with the first problem found: the
// URL's, then the credentials'.
func (e targetEntry) settings(readFile func(string) ([]byte, error), timeout time.Duration) (kea.Settings, error) {
	switch {
	case e.URL == controlURL{}:
		return kea.Settings{}, errTargetWithoutURL
	case e.URL.problem != nil:
		return kea.Settings{}, fmt.Errorf("url %w", e.URL.problem)
	case e.URL.user != "" || !e.URL.password.IsZero():
		return kea.Settings{}, errTargetURLCredentials
	case e.User != "" && e.PasswordFile.IsZero():
		return kea.Settings{}, errTargetUserWithoutPassword
	case e.User == "" && !e.PasswordFile.IsZero():
		return kea.Settings{}, errTargetPasswordWithoutUser
	}
	settings := kea.Settings{URL: e.URL.target, Service: supportedService, Timeout: timeout}
	if e.User == "" {
		return settings, nil
	}
	password, err := readPassword(readFile, e.PasswordFile)
	if err != nil {
		return kea.Settings{}, fmt.Errorf("read password_file: %w", err)
	}
	if password.IsZero() {
		return kea.Settings{}, errTargetEmptyPassword
	}
	settings.User, settings.Password = e.User, password
	return settings, nil
}
