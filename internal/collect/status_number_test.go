package collect

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for status_number.go: sending a field that holds one number as a
// gauge.

func TestANumberIsSentWithTheLabelValuesItIsGiven(t *testing.T) {
	// A daemon field's family has no labels and a partner field's is
	// labelled by relationship and peer; the one reader serves both, so the
	// series carries exactly the label values the caller gives.
	tests := []struct {
		name        string
		source      numberField
		labelValues []string
		wantLabels  map[string]string
	}{
		{"none", numberField{"thread-pool-size", threadPoolSize, asReported}, nil, map[string]string{}},
		{"a relationship's and a peer's", numberField{"clock-skew", partnerClockSkew, asReported},
			[]string{"kea-primary", "kea-standby"}, map[string]string{"relationship": "kea-primary", "peer": "kea-standby"}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			fields := map[string]json.RawMessage{testCase.source.name: json.RawMessage(`4`)}
			out := make(chan prometheus.Metric, 1)
			var notes collecttest.KeyRecorder

			// Act
			emitNumber(out, fields, testCase.source, &notes, testCase.labelValues...)

			// Assert
			if len(out) != 1 {
				t.Fatalf("sent %d metrics, want 1", len(out))
			}
			metric := <-out
			if value := promtest.Value(t, metric); metric.Desc() != testCase.source.family || value != 4 {
				t.Errorf("sent %v at %v, want %v at 4", metric.Desc(), value, testCase.source.family)
			}
			if got := promtest.Labels(promtest.Written(t, metric)); !maps.Equal(got, testCase.wantLabels) {
				t.Errorf("labels = %v, want %v", got, testCase.wantLabels)
			}
			if len(notes.Keys) != 0 {
				t.Errorf("noted %q for a number, want nothing", notes.Keys)
			}
		})
	}
}
