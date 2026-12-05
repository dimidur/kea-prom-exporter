package ha

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/scrape/scrapetest"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

// Tests for reading.go: the HA families, and the metrics the HA list of a
// status-get reply yields.
//
// The hand-written payloads in this package's tests follow the constraints in
// CONTRIBUTING.md, under "Tests without a Kea instance".

func TestAnHAListThatDoesNotDecodeIsAnErrorAndNoMetric(t *testing.T) {
	// A high-availability list that does not decode is a broken reply, not an
	// absent HA hook: reporting ha_enabled 0 for it would pass a broken
	// scrape off as a server without the hook.

	// Arrange
	collector := emitting(json.RawMessage(`{"high-availability":"not-an-array"}`))

	// Act
	metrics := scrapetest.CollectAll(collector)

	// Assert
	if collector.Err == nil || !strings.Contains(collector.Err.Error(), "high-availability") {
		t.Errorf("Emit error = %v, want the decode failure, naming the list", collector.Err)
	}
	if len(metrics) != 0 {
		t.Errorf("Emit sent %d metrics for a list it could not read, want none", len(metrics))
	}
}

func TestHAHookAbsentIsDistinguishableFromScrapeFailure(t *testing.T) {
	// No relationships, whether the high-availability key is missing, null
	// or an empty list, means the hook is not loaded. That must be an
	// explicit 0, not silence, or it is indistinguishable from status-get
	// having failed; and it is not an error, or the scrape would fail.
	tests := []struct {
		name   string
		status string
	}{
		{"no high-availability key", `{"pid":1,"uptime":10}`},
		{"a null high-availability list", `{"high-availability":null}`},
		{"an empty high-availability list", `{"high-availability":[]}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			collector := emitting(json.RawMessage(testCase.status))
			expected := `
# HELP kea_dhcp4_ha_enabled 1 when Kea reports an HA relationship, 0 when the HA hook is not loaded.
# TYPE kea_dhcp4_ha_enabled gauge
kea_dhcp4_ha_enabled 0
`

			// Act + Assert
			if err := testutil.CollectAndCompare(collector, strings.NewReader(expected), "kea_dhcp4_ha_enabled"); err != nil {
				t.Errorf("ha_enabled: %v", err)
			}
			if collector.Err != nil {
				t.Errorf("Emit error = %v with the HA hook absent, want none", collector.Err)
			}
		})
	}
}

func TestTheHealthyCaptureYieldsItsHARelationship(t *testing.T) {
	// The values the HA list of a real Kea capture yields: the primary of a
	// hot-standby pair, in touch with its standby.

	// Arrange
	collector := emitting(keatest.Arguments(t, keatest.StatusGet))
	expected := `
# HELP kea_dhcp4_ha_communication_interrupted 1 if HA communication with the partner is interrupted, else 0.
# TYPE kea_dhcp4_ha_communication_interrupted gauge
kea_dhcp4_ha_communication_interrupted{peer="kea-standby",relationship="kea-primary"} 0
# HELP kea_dhcp4_ha_enabled 1 when Kea reports an HA relationship, 0 when the HA hook is not loaded.
# TYPE kea_dhcp4_ha_enabled gauge
kea_dhcp4_ha_enabled 1
# HELP kea_dhcp4_ha_local_state_info HA state of this peer (info-metric; value always 1; state in label).
# TYPE kea_dhcp4_ha_local_state_info gauge
kea_dhcp4_ha_local_state_info{mode="hot-standby",peer="kea-standby",relationship="kea-primary",role="primary",state="hot-standby"} 1
# HELP kea_dhcp4_ha_partner_in_touch 1 once Kea has a state for the HA partner, including unavailable after a failed heartbeat, else 0.
# TYPE kea_dhcp4_ha_partner_in_touch gauge
kea_dhcp4_ha_partner_in_touch{peer="kea-standby",relationship="kea-primary"} 1
# HELP kea_dhcp4_ha_partner_last_contact_seconds Seconds since this peer's last successful heartbeat to the HA partner, or since the HA service started if none has succeeded. Absent until Kea has a state for the partner.
# TYPE kea_dhcp4_ha_partner_last_contact_seconds gauge
kea_dhcp4_ha_partner_last_contact_seconds{peer="kea-standby",relationship="kea-primary"} 2
`

	// Act + Assert
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected),
		"kea_dhcp4_ha_local_state_info", "kea_dhcp4_ha_communication_interrupted",
		"kea_dhcp4_ha_enabled", "kea_dhcp4_ha_partner_in_touch",
		"kea_dhcp4_ha_partner_last_contact_seconds"); err != nil {
		t.Errorf("HA metrics: %v", err)
	}
	if collector.Err != nil {
		t.Errorf("reading the healthy capture failed: %v", collector.Err)
	}
}

func TestStandbyPeerFromALiveCapture(t *testing.T) {
	// Captured from the standby of a live hot-standby pair. Its scopes list
	// is empty, and remote.age is 0 while in-touch is true, which is what a
	// healthy just-contacted partner looks like, not a never-contacted one.
	// None of that appears in the primary's capture, and the
	// age-0-but-in-touch case is exactly what the in-touch gate was built for.

	// Arrange
	collector := emitting(keatest.Arguments(t, keatest.StatusGetStandby))
	expected := `
# HELP kea_dhcp4_ha_enabled 1 when Kea reports an HA relationship, 0 when the HA hook is not loaded.
# TYPE kea_dhcp4_ha_enabled gauge
kea_dhcp4_ha_enabled 1
# HELP kea_dhcp4_ha_local_state_info HA state of this peer (info-metric; value always 1; state in label).
# TYPE kea_dhcp4_ha_local_state_info gauge
kea_dhcp4_ha_local_state_info{mode="hot-standby",peer="kea-primary",relationship="kea-primary",role="standby",state="hot-standby"} 1
# HELP kea_dhcp4_ha_partner_in_touch 1 once Kea has a state for the HA partner, including unavailable after a failed heartbeat, else 0.
# TYPE kea_dhcp4_ha_partner_in_touch gauge
kea_dhcp4_ha_partner_in_touch{peer="kea-primary",relationship="kea-primary"} 1
# HELP kea_dhcp4_ha_partner_last_contact_seconds Seconds since this peer's last successful heartbeat to the HA partner, or since the HA service started if none has succeeded. Absent until Kea has a state for the partner.
# TYPE kea_dhcp4_ha_partner_last_contact_seconds gauge
kea_dhcp4_ha_partner_last_contact_seconds{peer="kea-primary",relationship="kea-primary"} 0
`

	// Act + Assert: age 0 with in-touch true must be exported, not withheld:
	// the gate is on in-touch, not on the value being non-zero.
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected),
		"kea_dhcp4_ha_enabled", "kea_dhcp4_ha_local_state_info",
		"kea_dhcp4_ha_partner_in_touch", "kea_dhcp4_ha_partner_last_contact_seconds"); err != nil {
		t.Errorf("standby HA metrics: %v", err)
	}
}
