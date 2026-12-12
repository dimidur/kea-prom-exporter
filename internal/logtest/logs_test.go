package logtest

import (
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/slogtest"
	"time"
)

// Tests for logs.go: a logger that writes nothing, and one that keeps every
// record.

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

// asSlogtestResult is record in the shape slogtest reads: the standard keys,
// time only when set, and each group as a nested map.
func asSlogtestResult(record Record) map[string]any {
	result := map[string]any{slog.LevelKey: record.Level, slog.MessageKey: record.Message}
	if !record.logged.IsZero() {
		result[slog.TimeKey] = record.logged
	}
	for key, value := range record.Attrs {
		path := strings.Split(key, ".")
		group := result
		for _, name := range path[:len(path)-1] {
			inner, ok := group[name].(map[string]any)
			if !ok {
				inner = map[string]any{}
				group[name] = inner
			}
			group = inner
		}
		group[path[len(path)-1]] = value.Any()
	}
	return result
}

func TestTheCapturingLoggerFollowsSlogsRulesForAHandler(t *testing.T) {
	// The records a test reads are what a correct handler would write:
	// attributes resolved, empty ones dropped, and groups nested as slog
	// defines, so a test reads what any handler in production would.

	// Arrange
	var records *Records

	// Act + Assert: slogtest runs each case against a fresh handler and
	// checks the record it kept.
	slogtest.Run(t,
		func(*testing.T) slog.Handler {
			var logger *slog.Logger
			logger, records = CapturingLogger(slog.LevelInfo)
			return logger.Handler()
		},
		func(t *testing.T) map[string]any {
			kept := records.All()
			if len(kept) != 1 {
				t.Fatalf("kept %d records, want 1", len(kept))
			}
			return asSlogtestResult(kept[0])
		})
}

func TestAGroupWithNoNameOpensNoGroup(t *testing.T) {
	// slog.Handler's contract has WithGroup return the receiver for an empty
	// name. slog.Logger never passes one on, so slogtest cannot reach it; a
	// handler wrapping this one can.

	// Arrange
	logger, records := CapturingLogger(slog.LevelInfo)

	// Act
	slog.New(logger.Handler().WithGroup("")).Info("message", "key", "value")

	// Assert
	if kept := records.All(); len(kept) != 1 || kept[0].Attrs["key"].String() != "value" {
		t.Errorf("kept %+v, want key at the top level", kept)
	}
}

func TestTheCapturingLoggerKeepsWhatIsAtItsLevel(t *testing.T) {
	// The capturing logger keeps what is at its level and above, with its
	// level, message and attributes.

	// Arrange
	logger, records := CapturingLogger(slog.LevelInfo)

	// Act
	logger.Debug("below the level", "key", "dropped")
	logger.Warn("above the level", "key", "kept")

	// Assert
	kept := records.All()
	if len(kept) != 1 || kept[0].Level != slog.LevelWarn || kept[0].Message != "above the level" ||
		kept[0].Attrs["key"].String() != "kept" {
		t.Errorf("kept %+v, want only the warning and its key", kept)
	}
}

func TestValuesReadsTheAttributeOfEachRecordWithTheMessage(t *testing.T) {
	// The attribute is read from the records whose message is exactly the
	// one given, in the order logged: a message with more text around it, or
	// the message as another attribute's value, is not one, and a record
	// without the attribute adds nothing.

	// Arrange
	logger, records := CapturingLogger(slog.LevelDebug)
	logger.Debug("unhandled thing", "key", "first")
	logger.Info("something else", "key", "other message")
	logger.Debug("unhandled thing, and more", "key", "suffixed")
	logger.Debug("something else", "note", "unhandled thing", "key", "in a value")
	logger.Debug("unhandled thing", "other", "no key")
	logger.Debug("unhandled thing", "key", "second, with a space")

	// Act
	values := records.Values("unhandled thing", "key")

	// Assert
	if want := []string{"first", "second, with a space"}; !slices.Equal(values, want) {
		t.Errorf("Values = %q, want %q", values, want)
	}
}

func TestHasFindsARecordByLevelMessageAndAttributes(t *testing.T) {
	// A record matches only when its level and exact message match and each
	// attribute asked for is there with an equal value; one it lacks, or
	// holds with another value, is no match.
	tests := []struct {
		name    string
		level   slog.Level
		message string
		attrs   []slog.Attr
		want    bool
	}{
		{"level and message", slog.LevelInfo, "shutting down", nil, true},
		{"an attribute equal to its own", slog.LevelInfo, "shutting down", []slog.Attr{slog.Duration("grace", time.Minute)}, true},
		{"another level", slog.LevelWarn, "shutting down", nil, false},
		{"another message", slog.LevelInfo, "shutting", nil, false},
		{"an attribute with another value", slog.LevelInfo, "shutting down", []slog.Attr{slog.Duration("grace", time.Second)}, false},
		{"an attribute the record lacks", slog.LevelInfo, "shutting down", []slog.Attr{slog.String("absent", "x")}, false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			logger, records := CapturingLogger(slog.LevelDebug)
			logger.Info("shutting down", "grace", time.Minute, "other", "x")

			// Act
			got := records.Has(testCase.level, testCase.message, testCase.attrs...)

			// Assert
			if got != testCase.want {
				t.Errorf("Has = %v, want %v", got, testCase.want)
			}
		})
	}
}

func TestConcurrentRecordsAreEachKept(t *testing.T) {
	// Overlapping scrapes log at the same time: an unsynchronised write is
	// what `go test -race` flags here, and a lost record shows in the count.

	// Arrange
	logger, records := CapturingLogger(slog.LevelInfo)
	const loggers, each = 4, 25

	// Act
	var logging sync.WaitGroup
	for range loggers {
		logging.Go(func() {
			for range each {
				logger.Info("concurrent")
			}
		})
	}
	logging.Wait()

	// Assert
	if got := len(records.All()); got != loggers*each {
		t.Errorf("kept %d records, want %d", got, loggers*each)
	}
}
