package redact

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/logtest"
)

// Tests for marker.go: the marker shown in place of a secret.

// sentinel is a secret no output may contain.
const sentinel = "SENTINEL-hunter2"

// secret holds a value behind a pointer and embeds a Marker, the shape a
// type holding a secret takes.
type secret struct {
	Marker
	value *string
}

// newSecret returns a secret holding sentinel.
func newSecret() secret {
	value := sentinel
	return secret{value: &value}
}

// holder holds a secret in a field fmt cannot call methods on.
type holder struct {
	held secret
}

func TestAMarkerShowsTheMarkerWhateverTheVerb(t *testing.T) {
	// A Marker, and a struct that embeds one, formatted into an error or a
	// log line, shows the marker for every verb fmt hands to Format. For
	// %p, a misused %w, and a field fmt cannot reach methods through, fmt
	// shows the struct without calling Format, and the value behind its
	// pointer stays out of sight.
	verbs := []struct {
		verb       string
		wantMarker bool
	}{
		{"%v", true}, {"%+v", true}, {"%#v", true}, {"%s", true}, {"%q", true},
		{"%x", true}, {"%X", true}, {"%d", true}, {"%10s", true},
		{"%p", false}, {"%w", false},
	}
	for _, testCase := range verbs {
		t.Run(testCase.verb, func(t *testing.T) {
			// Arrange
			embedding, verb := newSecret(), testCase.verb

			// Act
			marker := fmt.Sprintf(verb, Marker{})
			alone := fmt.Sprintf(verb, embedding)
			wrapped := fmt.Errorf(verb, embedding).Error()
			held := fmt.Sprintf(verb, holder{held: embedding})

			// Assert
			for _, printed := range []string{marker, alone, wrapped, held} {
				if strings.Contains(printed, sentinel) {
					t.Errorf("Sprintf(%q) = %q, want no secret in it", verb, printed)
				}
			}
			if testCase.wantMarker && (marker != shown || alone != shown) {
				t.Errorf("Sprintf(%q) = %q for a Marker and %q embedded, want %s for both", verb, marker, alone, shown)
			}
		})
	}
}

func TestAMarkerLogsAsTheMarker(t *testing.T) {
	// slog resolves a LogValuer before any handler sees it, so a Marker,
	// and a struct that embeds one, is the marker in every record, and
	// neither of slog's own handlers writes the value it stands in for.
	handlers := []struct {
		name string
		new  func(*bytes.Buffer) slog.Handler
	}{
		{"text", func(out *bytes.Buffer) slog.Handler { return slog.NewTextHandler(out, nil) }},
		{"json", func(out *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(out, nil) }},
	}
	for _, handler := range handlers {
		t.Run(handler.name, func(t *testing.T) {
			// Arrange
			embedding := newSecret()
			recording, records := logtest.CapturingLogger(slog.LevelInfo)
			var out bytes.Buffer
			rendering := slog.New(handler.new(&out))

			// Act
			for _, logger := range []*slog.Logger{recording, rendering} {
				logger.Info("probe", "marker", Marker{}, "secret", embedding, "holder", holder{held: embedding})
			}

			// Assert
			if !records.Has(slog.LevelInfo, "probe", slog.String("marker", shown), slog.String("secret", shown)) {
				t.Errorf("records = %+v, want the marker and the embedding logged as %s", records.All(), shown)
			}
			if strings.Contains(out.String(), sentinel) || !strings.Contains(out.String(), shown) {
				t.Errorf("%s handler wrote %q, want %s and no secret", handler.name, out.String(), shown)
			}
		})
	}
}
