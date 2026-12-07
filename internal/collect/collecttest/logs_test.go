package collecttest

import (
	"log/slog"
	"slices"
	"strings"
	"testing"
)

// Tests for logs.go: a logger that records text, and reading it back.

func TestTheCapturingLoggerKeepsWhatIsAtItsLevelAndTheQuietOneNothing(t *testing.T) {
	// The capturing logger keeps what is at its level and above, and the
	// quiet logger writes nowhere.

	// Arrange
	logger, logs := CapturingLogger(slog.LevelInfo)

	// Act
	logger.Debug("below the level")
	logger.Info("at the level")
	QuietLogger.Error("never written")

	// Assert
	if !strings.Contains(logs.String(), "at the level") || strings.Contains(logs.String(), "below the level") {
		t.Errorf("captured %q, want the info line only", logs.String())
	}
	if strings.Contains(logs.String(), "never written") {
		t.Error("the quiet logger wrote to the capturing logger's buffer")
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
