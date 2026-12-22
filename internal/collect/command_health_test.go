package collect

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for command_health.go: what a command's health carries from one
// round to the next.

// reported returns what health reports for outcome: its up value, nil when
// it reports none, and its count of failures.
func reported(t *testing.T, health *commandHealth, outcome commandOutcome) (up *float64, count float64) {
	t.Helper()
	out := make(chan prometheus.Metric, 2)
	health.report(out, outcome)
	close(out)
	for metric := range out {
		value := promtest.Value(t, metric)
		switch metric.Desc() {
		case commandUp:
			up = &value
		case scrapeErrors:
			count = value
		}
	}
	return up, count
}

func TestACommandIsUpAsItsLastAttemptWentAndKeepsItsCount(t *testing.T) {
	// A command is up as it went in the round, and in a round that does not
	// send it, as its last attempt went; before its first attempt it has no
	// up value at all, since 0 would fire an alert and 1 would claim a
	// success. Its failures are a counter, which a success must never lower,
	// as Prometheus reads a drop as a reset. A cancellation says nothing
	// about the command: it is down in its own round, but neither counted
	// nor its last attempt. A stale failure is still a failure.
	refused := commandOutcome{kind: failed, err: errors.New("refused")}
	cancelled := commandOutcome{kind: failed, err: fmt.Errorf("kea call: %w", context.Canceled)}
	stale := commandOutcome{kind: failed, err: errors.New("refused"), stale: true}
	answered := commandOutcome{kind: succeeded}
	none := commandOutcome{kind: notSent}
	down, isUp := 0.0, 1.0
	tests := []struct {
		name      string
		outcomes  []commandOutcome
		wantUp    *float64
		wantCount float64
	}{
		{"before its first attempt", []commandOutcome{none}, nil, 0},
		{"answered", []commandOutcome{answered}, &isUp, 0},
		{"refused", []commandOutcome{refused}, &down, 1},
		{"stale", []commandOutcome{stale}, &down, 1},
		{"not sent after a refusal", []commandOutcome{refused, none}, &down, 1},
		{"not sent after an answer", []commandOutcome{answered, none}, &isUp, 0},
		{"answered after refusals", []commandOutcome{refused, refused, refused, answered}, &isUp, 3},
		{"cancelled", []commandOutcome{answered, cancelled}, &down, 0},
		{"not sent after a cancellation", []commandOutcome{answered, cancelled, none}, &isUp, 0},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			health := &commandHealth{name: "first"}
			last := len(testCase.outcomes) - 1
			for _, earlier := range testCase.outcomes[:last] {
				reported(t, health, earlier)
			}

			// Act
			up, count := reported(t, health, testCase.outcomes[last])

			// Assert
			if (up == nil) != (testCase.wantUp == nil) || (up != nil && *up != *testCase.wantUp) || count != testCase.wantCount {
				t.Errorf("up %v, count %v; want %v and %v", upText(up), count, upText(testCase.wantUp), testCase.wantCount)
			}
		})
	}
}

// upText returns the up value up points to, or "none" for nil.
func upText(up *float64) any {
	if up == nil {
		return "none"
	}
	return *up
}
