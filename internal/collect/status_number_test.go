package collect

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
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
			var notes KeyCounter

			// Act
			emitNumber(out, fields, testCase.source, &notes, testCase.labelValues...)

			// Assert
			if len(out) != 1 {
				t.Fatalf("sent %d metrics, want 1", len(out))
			}
			metric := <-out
			var written dto.Metric
			if err := metric.Write(&written); err != nil {
				t.Fatalf("write %v: %v", metric.Desc(), err)
			}
			if metric.Desc() != testCase.source.family || promtest.SampleValue(&written) != 4 {
				t.Errorf("sent %v at %v, want %v at 4", metric.Desc(), promtest.SampleValue(&written), testCase.source.family)
			}
			if got := promtest.Labels(&written); !maps.Equal(got, testCase.wantLabels) {
				t.Errorf("labels = %v, want %v", got, testCase.wantLabels)
			}
			if len(notes.Keys) != 0 {
				t.Errorf("noted %q for a number, want nothing", notes.Keys)
			}
		})
	}
}
