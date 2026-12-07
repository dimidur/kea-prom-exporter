// Package logtest provides a logger that discards everything and one that
// records text, and reads an attribute's values back from that text.
package logtest

// A logger that records text, and reading an attribute's values back from
// that text.
//
// One reason to change: how log text is written, or read back.

import (
	"bytes"
	"log/slog"
	"strconv"
	"strings"
)

// QuietLogger discards everything.
var QuietLogger = slog.New(slog.DiscardHandler)

// CapturingLogger returns a text logger that records records at level and
// above, and the buffer it writes them to.
func CapturingLogger(level slog.Level) (*slog.Logger, *bytes.Buffer) {
	var logs bytes.Buffer
	return slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: level})), &logs
}

// AttributeValues returns the value of attribute on each line of logs whose
// message is exactly message, in the order logged.
func AttributeValues(logs, message, attribute string) []string {
	var values []string
	for line := range strings.SplitSeq(logs, "\n") {
		if _, rest, found := strings.Cut(line, " msg="); !found || loggedValue(rest) != message {
			continue
		}
		if _, rest, found := strings.Cut(line, " "+attribute+"="); found {
			values = append(values, loggedValue(rest))
		}
	}
	return values
}

// loggedValue is the value a text log line holds at the start of rest:
// quoted when it needs to be, as slog's text handler writes it, and ending at
// the next space otherwise.
func loggedValue(rest string) string {
	if quoted, err := strconv.QuotedPrefix(rest); err == nil {
		// Unquote cannot fail on what QuotedPrefix accepted.
		value, _ := strconv.Unquote(quoted)
		return value
	}
	value, _, _ := strings.Cut(rest, " ")
	return value
}
