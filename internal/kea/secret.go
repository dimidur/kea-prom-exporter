package kea

// The control socket's password, held so that it cannot be printed.
//
// One reason to change: how the password is held.

import (
	"github.com/dimidur/kea-prom-exporter/internal/redact"
)

// Password is the control socket's basic auth password, which nothing that
// prints or logs it shows. Formatted by fmt or logged through slog, it shows
// the marker of the redact.Marker it embeds. Where fmt does not call its
// methods, for %p, a misused %w, or a field it cannot reach methods through,
// such as an unexported one, fmt shows the address the value is behind. The
// zero Password is the empty one.
type Password struct {
	redact.Marker
	value *string
}

// NewPassword returns the Password whose value is value; for "", the zero
// Password.
func NewPassword(value string) Password {
	if value == "" {
		return Password{}
	}
	return Password{value: &value}
}

// IsZero reports whether the password is the zero, empty one.
func (p Password) IsZero() bool {
	return p.value == nil
}

// reveal returns the password's value.
func (p Password) reveal() string {
	if p.value == nil {
		return ""
	}
	return *p.value
}
