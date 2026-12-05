package scrapetest

// The log a test writes to, and how it reads that log back: the keys a
// scrape noted as ones it cannot read reach only the log.
//
// One reason to change: how a test's log is written, which is what reading
// it back depends on.

import (
	"bytes"
	"log/slog"
	"strconv"
	"strings"
)

// QuietLogger discards everything, for tests that do not look at the log.
var QuietLogger = slog.New(slog.DiscardHandler)

// CapturingLogger returns a text logger that records records at level and
// above, and the buffer it writes them to. LoggedKeys reads that text.
func CapturingLogger(level slog.Level) (*slog.Logger, *bytes.Buffer) {
	var logs bytes.Buffer
	return slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: level})), &logs
}

// LoggedKeys returns the value of attribute on each line of logs that holds
// message, in the order logged: the keys a scrape noted as ones it cannot
// read.
func LoggedKeys(logs, message, attribute string) []string {
	var keys []string
	for line := range strings.SplitSeq(logs, "\n") {
		if !strings.Contains(line, message) {
			continue
		}
		if _, rest, found := strings.Cut(line, " "+attribute+"="); found {
			keys = append(keys, loggedValue(rest))
		}
	}
	return keys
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
