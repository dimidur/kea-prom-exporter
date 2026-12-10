package logtest

import (
	"log/slog"
	"math"
	"slices"
	"strings"
	"testing"
)

// Tests for logs.go: a logger that writes nothing, a logger that records
// text, and reading it back.

func TestTheCapturingLoggerKeepsWhatIsAtItsLevel(t *testing.T) {
	// The capturing logger keeps what is at its level and above.

	// Arrange
	logger, logs := CapturingLogger(slog.LevelInfo)

	// Act
	logger.Debug("below the level")
	logger.Info("at the level")

	// Assert
	if !strings.Contains(logs.String(), "at the level") || strings.Contains(logs.String(), "below the level") {
		t.Errorf("captured %q, want the info line only", logs.String())
	}
}

func TestTheQuietLoggerIsOffAtEveryLevel(t *testing.T) {
	// The quiet logger writes nowhere: a test that does not read the log
	// keeps its output free of the code's log lines.

	// Arrange
	levels := []slog.Level{math.MinInt, slog.LevelDebug, slog.LevelError, math.MaxInt}

	// Act
	var enabled []slog.Level
	for _, level := range levels {
		if QuietLogger.Enabled(t.Context(), level) {
			enabled = append(enabled, level)
		}
	}

	// Assert
	if len(enabled) > 0 {
		t.Errorf("the quiet logger is enabled at %v, want it off at every level", enabled)
	}
}

func TestAttributeValuesReadsTheAttributeOfEachMatchingLine(t *testing.T) {
	// The attribute is read from the lines whose message is exactly the one
	// given, in the order logged, quoted or not: a message with more text
	// around it, or the message as another attribute's value, is not one.

	// Arrange
	logger, logs := CapturingLogger(slog.LevelDebug)
	logger.Debug("unhandled thing", "key", "plain")
	logger.Info("something else", "key", "other message")
	logger.Debug("unhandled thing, and more", "key", "suffixed")
	logger.Debug("an unhandled thing", "key", "prefixed")
	logger.Debug("something else", "note", "unhandled thing", "key", "in a value")
	logger.Debug("unhandled thing", "key", "needs quoting")

	// Act
	values := AttributeValues(logs.String(), "unhandled thing", "key")

	// Assert
	if want := []string{"plain", "needs quoting"}; !slices.Equal(values, want) {
		t.Errorf("AttributeValues = %q, want %q", values, want)
	}
}
