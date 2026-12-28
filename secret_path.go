package main

// The path of the Kea password file, held so that it cannot be printed.
//
// One reason to change: how the password file's path is held.

import (
	"github.com/dimidur/kea-prom-exporter/internal/redact"
)

// secretPath is the path of a file that holds the Kea password. Where a
// secret is kept is sensitive too, so formatted by fmt or logged through
// slog it shows the marker of the redact.Marker it embeds, and the path is
// behind a pointer, so where fmt does not call its methods it shows an
// address. The zero secretPath names no file.
type secretPath struct {
	redact.Marker
	value *string
}

// newSecretPath returns the secretPath for path; for "", the zero one.
func newSecretPath(path string) secretPath {
	if path == "" {
		return secretPath{}
	}
	return secretPath{value: &path}
}

// UnmarshalText reads a path as newSecretPath does. It never fails.
func (f *secretPath) UnmarshalText(text []byte) error {
	*f = newSecretPath(string(text))
	return nil
}

// IsZero reports whether no file is named.
func (f secretPath) IsZero() bool {
	return f.value == nil
}

// path returns the file's path; "" when no file is named.
func (f secretPath) path() string {
	if f.value == nil {
		return ""
	}
	return *f.value
}
