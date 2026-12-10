package statustest

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/logtest"
)

// Tests for logged.go: reading the unread fields back from the log.

func TestLoggedUnhandledReadsTheFieldOfEachUnhandledRecord(t *testing.T) {
	// The unread fields are read from the records whose message is the
	// unhandled-field message exactly, so a message reworded or extended is
	// not counted.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	logger.Debug("unhandled status field; extend the status-get reading to handle it", "field", "sockets.status")
	logger.Debug("unhandled status field; reworded", "field", "sockets.reworded")
	logger.Debug("unhandled status field; extend the status-get reading to handle it, and more", "field", "sockets.extended")
	logger.Debug("something else", "field", "pid")

	// Act
	logged := LoggedUnhandled(records)

	// Assert
	if want := []string{"sockets.status"}; !slices.Equal(logged, want) {
		t.Errorf("LoggedUnhandled = %q, want %q", logged, want)
	}
}
