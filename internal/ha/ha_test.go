package ha

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
)

// Tests for ha.go: the HA families, and the metrics the HA list of a
// status-get reply yields.
//
// The hand-written payloads in this package's tests follow the constraints in
// CONTRIBUTING.md, under "Tests without a Kea instance", except those marked
// as defending against input Kea never sends.

func TestAnHAListThatDoesNotDecodeIsAnErrorAndNoMetric(t *testing.T) {
	// A high-availability list that does not decode is a broken reply, not an
	// absent HA hook: reporting ha_enabled 0 for it would pass a broken
	// scrape off as a server without the hook.

	// Arrange
	collector := collectorOf(json.RawMessage(`{"high-availability":"not-an-array"}`))

	// Act
	metrics := promtest.CollectAll(collector)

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
	// having failed; and it is not an error, or the scrape would fail. Kea
	// leaves the key out; the null and empty lists defend against input Kea
	// never sends.
	tests := []struct {
		name      string
		arguments json.RawMessage
	}{
		{"no high-availability key", keatest.Arguments(t, keatest.StatusGetNoHA)},
		{"a null high-availability list", json.RawMessage(`{"high-availability":null}`)},
		{"an empty high-availability list", json.RawMessage(`{"high-availability":[]}`)},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			collector := collectorOf(testCase.arguments)
			expected := "kea_dhcp4_ha_enabled 0\n"

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			if got := promtest.Series(t, families, "kea_dhcp4_ha_enabled"); got != expected {
				t.Errorf("ha_enabled:\n%s\nwant:\n%s", got, expected)
			}
			if collector.Err != nil {
				t.Errorf("Emit error = %v with the HA hook absent, want none", collector.Err)
			}
		})
	}
}

func TestAPrimaryInTouchWithItsStandbyIsExportedAsReported(t *testing.T) {
	// The values the HA list of a real Kea capture yields: the primary of a
	// hot-standby pair, in touch with its standby.

	// Arrange
	collector := collectorOf(keatest.Arguments(t, keatest.StatusGet))
	expected := `kea_dhcp4_ha_communication_interrupted{peer="kea-standby",relationship="kea-primary"} 0
kea_dhcp4_ha_enabled 1
kea_dhcp4_ha_partner_in_touch{peer="kea-standby",relationship="kea-primary"} 1
kea_dhcp4_ha_partner_last_contact_seconds{peer="kea-standby",relationship="kea-primary"} 2
kea_dhcp4_ha_relationship_info{mode="hot-standby",partner_role="standby",peer="kea-standby",relationship="kea-primary",role="primary"} 1
`

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.Series(t, families,
		"kea_dhcp4_ha_relationship_info", "kea_dhcp4_ha_communication_interrupted",
		"kea_dhcp4_ha_enabled", "kea_dhcp4_ha_partner_in_touch",
		"kea_dhcp4_ha_partner_last_contact_seconds"); got != expected {
		t.Errorf("HA series:\n%s\nwant:\n%s", got, expected)
	}
	if collector.Err != nil {
		t.Errorf("reading the healthy capture failed: %v", collector.Err)
	}
}

func TestAPartnerInTouchAtAgeZeroIsExported(t *testing.T) {
	// Captured from the standby of a live hot-standby pair. Its scopes list
	// is empty, and remote.age is 0 while in-touch is true, which is what a
	// healthy just-contacted partner looks like, not a never-contacted one.
	// None of that appears in the primary's capture, and the
	// age-0-but-in-touch case is exactly what the in-touch gate was built for.

	// Arrange
	collector := collectorOf(keatest.Arguments(t, keatest.StatusGetStandby))
	expected := `kea_dhcp4_ha_enabled 1
kea_dhcp4_ha_partner_in_touch{peer="kea-primary",relationship="kea-primary"} 1
kea_dhcp4_ha_partner_last_contact_seconds{peer="kea-primary",relationship="kea-primary"} 0
kea_dhcp4_ha_relationship_info{mode="hot-standby",partner_role="primary",peer="kea-primary",relationship="kea-primary",role="standby"} 1
`

	// Act
	families := promtest.Gather(t, collector)

	// Assert: age 0 with in-touch true must be exported, not withheld: the
	// gate is on in-touch, not on the value being non-zero.
	if got := promtest.Series(t, families,
		"kea_dhcp4_ha_enabled", "kea_dhcp4_ha_relationship_info",
		"kea_dhcp4_ha_partner_in_touch", "kea_dhcp4_ha_partner_last_contact_seconds"); got != expected {
		t.Errorf("standby HA series:\n%s\nwant:\n%s", got, expected)
	}
}
