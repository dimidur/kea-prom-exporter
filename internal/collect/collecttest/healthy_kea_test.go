package collecttest

import (
	"bytes"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for healthy_kea.go: the Kea that answers with the healthy captures.

func TestAHealthyKeaAnswersEachCommandWithItsCapture(t *testing.T) {
	// Tests of a whole scrape rely on every command being answered by the
	// real daemon's healthy reply; a command answered with another's
	// capture, or not at all, would fail them for the wrong reason.
	tests := []struct {
		command, capture string
	}{
		{"statistic-get-all", keatest.StatisticGetAll},
		{"status-get", keatest.StatusGet},
	}
	for _, testCase := range tests {
		t.Run(testCase.command, func(t *testing.T) {
			// Arrange
			kea := HealthyKea(t)

			// Act
			answered, err := kea.Call(t.Context(), testCase.command, nil)

			// Assert
			if want := keatest.Arguments(t, testCase.capture); err != nil || !bytes.Equal(answered, want) {
				t.Errorf("Call(%s) = %.40s..., %v, want the %s capture", testCase.command, answered, err, testCase.capture)
			}
		})
	}
}
