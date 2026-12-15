package main

// The path of the Kea password file, held so that it cannot be printed.
//
// One reason to change: how the password file's path is held.

import (
	"github.com/dimidur/kea-prom-exporter/internal/redact"
)

// passwordFile is the path of a file that holds the Kea password. Where a
// secret is kept is sensitive too, so formatted by fmt or logged through
// slog it shows the marker of the redact.Marker it embeds, and the path is
// behind a pointer, so where fmt does not call its methods it shows an
// address. The zero passwordFile names no file.
type passwordFile struct {
	redact.Marker
	value *string
}

// newPasswordFile returns the passwordFile for path; for "", the zero one.
func newPasswordFile(path string) passwordFile {
	if path == "" {
		return passwordFile{}
	}
	return passwordFile{value: &path}
}

// IsZero reports whether no file is named.
func (f passwordFile) IsZero() bool {
	return f.value == nil
}

// path returns the file's path; "" when no file is named.
func (f passwordFile) path() string {
	if f.value == nil {
		return ""
	}
	return *f.value
}
