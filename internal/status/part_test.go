package status_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/scrape/scrapetest"
	"github.com/dimidur/kea-prom-exporter/internal/status"
)

// Tests for part.go: sending status-get and handing its reply to what reads
// it.

func TestThePartSendsStatusGetAndReportsItsHAList(t *testing.T) {
	// One status-get per scrape, whose HA list reaches the HA reading: the
	// primary capture reports one relationship.

	// Arrange
	collector := scrapetest.Answering(status.NewPart(), keatest.Arguments(t, keatest.StatusGet))

	// Act
	families := scrapetest.Gather(t, collector)

	// Assert
	if got := collector.Part.Command(); got != "status-get" {
		t.Errorf("Command = %q, want status-get", got)
	}
	if got := scrapetest.SumOf(families, "kea_dhcp4_ha_enabled"); got != 1 {
		t.Errorf("kea_dhcp4_ha_enabled = %v, want 1 for the primary capture", got)
	}
}

func TestStatusGetDecodeErrorFailsTheScrape(t *testing.T) {
	// A status-get whose arguments do not decode is a broken scrape, not an
	// absent HA hook. Swallowing the error would report kea_up 1 with no HA
	// metrics, indistinguishable from the hook not being loaded. Arguments
	// that are not an object fail the same way as an HA list that is not a
	// list.
	tests := []struct {
		name      string
		arguments string
	}{
		{"arguments that are not an object", `[]`},
		{"an HA list that is not a list", `{"high-availability":"not-an-array"}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			collector := scrapetest.Answering(status.NewPart(), json.RawMessage(testCase.arguments))

			// Act
			scrapetest.CollectAll(collector)

			// Assert
			if collector.Err == nil || !strings.Contains(collector.Err.Error(), "decode status-get arguments") {
				t.Errorf("Scrape error = %v, want the decode failure attributed to status-get", collector.Err)
			}
		})
	}
}
