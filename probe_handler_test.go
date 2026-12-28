package main

import (
	"log/slog"
	"net/http"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/logtest"
)

// Tests for probe_handler.go: which target a request reaches, and how one
// that reaches none is refused.

// markedTargets are two targets whose handlers answer with their names.
func markedTargets() map[targetName]http.Handler {
	return map[targetName]http.Handler{"kea1": markerHandler{"kea1"}, "kea2": markerHandler{"kea2"}}
}

func TestAProbeIsAnsweredByTheTargetItNames(t *testing.T) {
	// A probe answered by another target would show one Kea's metrics as
	// another's, which no alert could tell.
	for _, name := range []string{"kea1", "kea2"} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			logger, records := logtest.CapturingLogger(slog.LevelDebug)
			handler := newProbeHandler(markedTargets(), logger)

			// Act
			response := serve(handler, "/probe?target="+name)

			// Assert
			if response.Code != http.StatusOK || response.Body.String() != name {
				t.Errorf("the probe is answered %d %q, want 200 by %s", response.Code, response.Body, name)
			}
			if logged := records.All(); len(logged) != 0 {
				t.Errorf("logged %+v, want nothing", logged)
			}
		})
	}
}

func TestAProbeThatChoosesNoTargetIsRefusedWithoutRepeatingIt(t *testing.T) {
	// The status tells a scrape configuration that is wrong, 400, from a name
	// that is, 404. The answer and the log repeat nothing of the request,
	// which may hold a URL with a password, nor say which targets there are.
	const notOne, unknown = "the target parameter must be given once, and not be empty", "no such target"
	tests := []struct {
		name   string
		query  string
		status int
		reason string
	}{
		{"no target", "", http.StatusBadRequest, notOne},
		{"an empty target", "?target=", http.StatusBadRequest, notOne},
		{"two targets", "?target=kea1&target=kea2", http.StatusBadRequest, notOne},
		{"the same target twice", "?target=kea1&target=kea1", http.StatusBadRequest, notOne},
		{"a target that does not decode", "?target=%zz" + sentinelPassword, http.StatusBadRequest, notOne},
		{"an unknown target", "?target=" + sentinelPassword, http.StatusNotFound, unknown},
		{"a URL", "?target=http://admin:" + sentinelPassword + "@kea1.test:8001/", http.StatusNotFound, unknown},
		{"another case", "?target=KEA1", http.StatusNotFound, unknown},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			logger, records := logtest.CapturingLogger(slog.LevelDebug)
			handler := newProbeHandler(markedTargets(), logger)

			// Act
			response := serve(handler, "/probe"+testCase.query)

			// Assert
			if response.Code != testCase.status || response.Body.String() != testCase.reason+"\n" {
				t.Errorf("the probe is answered %d %q, want %d %q", response.Code, response.Body, testCase.status, testCase.reason)
			}
			if logged := records.Values("probe refused", "reason"); !slices.Equal(logged, []string{testCase.reason}) || len(records.All()) != 1 {
				t.Errorf("logged %+v, want the refusal by its reason alone", records.All())
			}
			for _, record := range records.All() {
				for key, value := range record.Attrs {
					if holdsSecret(value.String()) {
						t.Errorf("the refusal's %s repeats the request: %s", key, value)
					}
				}
			}
		})
	}
}
