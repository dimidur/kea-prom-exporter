package scrapetest

import (
	"log/slog"
	"slices"
	"strings"
	"testing"
)

// Tests for logs.go: writing a test's log and reading it back.

func TestTheCapturingLoggerKeepsWhatIsAtItsLevelAndTheQuietOneNothing(t *testing.T) {
	// A test reads the log it captured, at the level it asked for, and a
	// test that does not look at the log writes nowhere.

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

func TestLoggedKeysReadsTheAttributeOfEachMatchingLine(t *testing.T) {
	// The keys a scrape noted reach only the debug log, so a test reads them
	// back from it, in the order logged, quoted or not.

	// Arrange
	logger, logs := CapturingLogger(slog.LevelDebug)
	logger.Debug("unhandled thing", "key", "plain")
	logger.Info("something else", "key", "ignored")
	logger.Debug("unhandled thing", "key", "needs quoting")

	// Act
	keys := LoggedKeys(logs.String(), "unhandled thing", "key")

	// Assert
	if want := []string{"plain", "needs quoting"}; !slices.Equal(keys, want) {
		t.Errorf("LoggedKeys = %q, want %q", keys, want)
	}
}
