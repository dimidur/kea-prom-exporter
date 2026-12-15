// Package redact shows a fixed marker in place of a secret when its holder
// is printed or logged.
package redact

// The marker shown in place of a secret.
//
// One reason to change: how a redacted value shows.

import (
	"fmt"
	"io"
	"log/slog"
)

// shown is what a Marker shows.
const shown = "[REDACTED]"

// Marker shows "[REDACTED]", whatever the fmt verb and flags it is formatted
// with, and wherever slog logs it. A struct that embeds a Marker has its
// methods promoted, and so shows the marker too.
type Marker struct{}

// Format writes the marker, whatever the verb and flags.
func (Marker) Format(state fmt.State, _ rune) {
	_, _ = io.WriteString(state, shown)
}

// LogValue is the marker, so slog's handlers log that.
func (Marker) LogValue() slog.Value {
	return slog.StringValue(shown)
}
