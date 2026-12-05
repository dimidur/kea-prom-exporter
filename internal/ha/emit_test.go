package ha

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

// Tests for emit.go: which HA metrics a status payload yields, and when.

func TestEveryHARelationshipIsExported(t *testing.T) {
	// A daemon can hold several HA relationships (hub-and-spoke), and every
	// one is exported, told apart by its labels. The two below differ in
	// every field, so exporting one twice or dropping either is visible.

	// Arrange: a list of {ha-servers, ha-mode} with no relationship
	// identifier of its own, which is all Kea reports.
	//
	// It follows the constraints in CONTRIBUTING.md, "Tests without a Kea
	// instance": the hub carries a different server name in each
	// relationship, and both are hot-standby. Roles follow the ARM too: the
	// central server is the standby in every relationship and each branch is
	// the primary.
	collector := partAnswering(json.RawMessage(`{"high-availability":[
	  {"ha-mode":"hot-standby","ha-servers":{
	   "local":{"role":"standby","state":"hot-standby","server-name":"server2"},
	   "remote":{"age":2,"communication-interrupted":false,"in-touch":true,
	             "last-state":"hot-standby","role":"primary","server-name":"server1"}}},
	  {"ha-mode":"hot-standby","ha-servers":{
	   "local":{"role":"standby","state":"partner-down","server-name":"server4"},
	   "remote":{"age":94,"communication-interrupted":true,"in-touch":true,
	             "last-state":"unavailable","role":"primary","server-name":"server3"}}}]}`))

	// relationship is min(local, remote): "server1" and "server3", the remote
	// names here rather than the local ones. Deriving it from local would
	// give server2/server4, so this payload distinguishes the two rules.
	expected := `
# HELP kea_dhcp4_ha_communication_interrupted 1 if HA communication with the partner is interrupted, else 0.
# TYPE kea_dhcp4_ha_communication_interrupted gauge
kea_dhcp4_ha_communication_interrupted{peer="server1",relationship="server1"} 0
kea_dhcp4_ha_communication_interrupted{peer="server3",relationship="server3"} 1
# HELP kea_dhcp4_ha_partner_last_contact_seconds Seconds since this peer's last successful heartbeat to the HA partner, or since the HA service started if none has succeeded. Absent until Kea has a state for the partner.
# TYPE kea_dhcp4_ha_partner_last_contact_seconds gauge
kea_dhcp4_ha_partner_last_contact_seconds{peer="server1",relationship="server1"} 2
kea_dhcp4_ha_partner_last_contact_seconds{peer="server3",relationship="server3"} 94
`

	// Act + Assert
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected),
		"kea_dhcp4_ha_communication_interrupted",
		"kea_dhcp4_ha_partner_last_contact_seconds"); err != nil {
		t.Errorf("multi-relationship metrics: %v", err)
	}
}

func TestRelationshipLabelIsIdenticalFromBothPeers(t *testing.T) {
	// Why relationship is min(local, remote) rather than the partner's name:
	// one exporter runs on each Kea node and each sees the other as its peer,
	// so a peer-derived label differs between the two views of one
	// relationship and cannot join them. Both captures are real, taken from
	// the two live nodes of one hot-standby pair.
	cases := []struct {
		name     string
		status   string
		wantPeer string
	}{
		{"primary view", keatest.StatusGet, "kea-standby"},
		{"standby view", keatest.StatusGetStandby, "kea-primary"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			collector := partAnswering(keatest.Arguments(t, testCase.status))

			// The relationship label is the same string in both subtests;
			// only peer flips. That is the property being pinned.
			expected := `
# HELP kea_dhcp4_ha_partner_in_touch 1 once Kea has a state for the HA partner, including unavailable after a failed heartbeat, else 0.
# TYPE kea_dhcp4_ha_partner_in_touch gauge
kea_dhcp4_ha_partner_in_touch{peer="` + testCase.wantPeer + `",relationship="kea-primary"} 1
`

			// Act + Assert
			if err := testutil.CollectAndCompare(collector, strings.NewReader(expected),
				"kea_dhcp4_ha_partner_in_touch"); err != nil {
				t.Errorf("%s: %v", testCase.name, err)
			}
		})
	}
}

func TestPartnerStateAndRoleAreExported(t *testing.T) {
	// Partner state is the other half of HA visibility: local state alone
	// cannot distinguish "my partner is syncing" from "my partner is gone".

	// Arrange: the real primary capture, whose partner reports hot-standby.
	collector := partAnswering(keatest.Arguments(t, keatest.StatusGet))
	expected := `
# HELP kea_dhcp4_ha_partner_state_info HA state of the partner as this peer last recorded it (info-metric; value always 1). Absent until Kea has a state for the partner, because it reports an empty state until then.
# TYPE kea_dhcp4_ha_partner_state_info gauge
kea_dhcp4_ha_partner_state_info{peer="kea-standby",relationship="kea-primary",role="standby",state="hot-standby"} 1
`

	// Act + Assert
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected),
		"kea_dhcp4_ha_partner_state_info"); err != nil {
		t.Errorf("partner state: %v", err)
	}
}

func TestPartnerStateIsOmittedWhenKeaReportsItEmpty(t *testing.T) {
	// Kea reports last-state:"" until it has a state for the partner
	// (docs/explanation/metrics.md, "Partner metrics before Kea has a partner
	// state"). Exporting that yields state="", so the metric is withheld
	// instead.

	// Arrange
	collector := partAnswering(json.RawMessage(`{"high-availability":[{"ha-mode":"hot-standby",
	  "ha-servers":{"local":{"role":"primary","state":"waiting","server-name":"a"},
	  "remote":{"age":0,"communication-interrupted":true,"in-touch":false,
	            "last-state":"","role":"standby","server-name":"b"}}}]}`))

	// Act
	got := testutil.CollectAndCount(collector, "kea_dhcp4_ha_partner_state_info")

	// Assert
	if got != 0 {
		t.Errorf("kea_dhcp4_ha_partner_state_info emitted %d series for a never-contacted partner, want none", got)
	}
}

func TestUnavailablePartnerStateIsStillExported(t *testing.T) {
	// "unavailable" is a real HA state that Kea records after a failed
	// heartbeat, with in-touch true. It is the most alertable partner state
	// there is, and the one most at risk from a gate written slightly too
	// broadly. The last-state gate and the in-touch gate are the same
	// condition (docs/explanation/metrics.md, "Partner metrics before Kea has a
	// partner state"), so no test can tell them apart.

	// Arrange: the partner-down capture, of the situation that produces this
	// state.
	collector := partAnswering(keatest.Arguments(t, keatest.StatusGetPartnerDown))
	expected := `
# HELP kea_dhcp4_ha_partner_state_info HA state of the partner as this peer last recorded it (info-metric; value always 1). Absent until Kea has a state for the partner, because it reports an empty state until then.
# TYPE kea_dhcp4_ha_partner_state_info gauge
kea_dhcp4_ha_partner_state_info{peer="kea-primary",relationship="kea-primary",role="primary",state="unavailable"} 1
`

	// Act + Assert
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected),
		"kea_dhcp4_ha_partner_state_info"); err != nil {
		t.Errorf("unavailable partner state: %v", err)
	}
}

func TestBackupServerHasNoPartnerMetrics(t *testing.T) {
	// Kea omits the remote half in passive-backup mode and on a backup server
	// (see partnerServer in payload.go). Decoding it into a value struct would
	// make that indistinguishable from a partner reporting zeroes, so the
	// exporter would claim communication is fine with a partner that does not
	// exist.
	// Local state is still exported, labelled with the only name Kea gave.

	// Arrange
	collector := partAnswering(json.RawMessage(`{"high-availability":[{"ha-mode":"passive-backup",
	  "ha-servers":{"local":{"role":"backup","state":"backup","server-name":"archive"}}}]}`))
	expected := `
# HELP kea_dhcp4_ha_local_state_info HA state of this peer (info-metric; value always 1; state in label).
# TYPE kea_dhcp4_ha_local_state_info gauge
kea_dhcp4_ha_local_state_info{mode="passive-backup",peer="archive",relationship="archive",role="backup",state="backup"} 1
`
	partnerMetrics := []string{
		"kea_dhcp4_ha_partner_in_touch",
		"kea_dhcp4_ha_partner_state_info",
		"kea_dhcp4_ha_communication_interrupted",
		"kea_dhcp4_ha_partner_last_contact_seconds",
	}

	// Act + Assert: local state present and labelled by the local name...
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected),
		"kea_dhcp4_ha_local_state_info"); err != nil {
		t.Errorf("backup local state: %v", err)
	}
	// ...and every partner metric absent rather than zero.
	for _, name := range partnerMetrics {
		if got := testutil.CollectAndCount(collector, name); got != 0 {
			t.Errorf("%s emitted %d series with no partner configured, want none", name, got)
		}
	}
}

func TestPartnerDownIsReported(t *testing.T) {
	// kea_dhcp4_ha_communication_interrupted is the metric people alert on,
	// and the other tests only ever see it at 0, so a constant 0 in its place
	// would pass them. A partner-down pair cannot be captured without
	// breaking production DHCP, so this is the live standby capture with the
	// one boolean flipped and the local state moved to partner-down, per the
	// capture carve-out in CONTRIBUTING.

	// Arrange
	collector := partAnswering(keatest.Arguments(t, keatest.StatusGetPartnerDown))
	expected := `
# HELP kea_dhcp4_ha_communication_interrupted 1 if HA communication with the partner is interrupted, else 0.
# TYPE kea_dhcp4_ha_communication_interrupted gauge
kea_dhcp4_ha_communication_interrupted{peer="kea-primary",relationship="kea-primary"} 1
# HELP kea_dhcp4_ha_local_state_info HA state of this peer (info-metric; value always 1; state in label).
# TYPE kea_dhcp4_ha_local_state_info gauge
kea_dhcp4_ha_local_state_info{mode="hot-standby",peer="kea-primary",relationship="kea-primary",role="standby",state="partner-down"} 1
# HELP kea_dhcp4_ha_partner_last_contact_seconds Seconds since this peer's last successful heartbeat to the HA partner, or since the HA service started if none has succeeded. Absent until Kea has a state for the partner.
# TYPE kea_dhcp4_ha_partner_last_contact_seconds gauge
kea_dhcp4_ha_partner_last_contact_seconds{peer="kea-primary",relationship="kea-primary"} 73
`

	// Act + Assert
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected),
		"kea_dhcp4_ha_communication_interrupted", "kea_dhcp4_ha_local_state_info",
		"kea_dhcp4_ha_partner_last_contact_seconds"); err != nil {
		t.Errorf("partner-down metrics: %v", err)
	}

	// Losing the partner is not a scrape failure: the exporter is fine and the
	// HA metrics are precisely how whoever runs it learns the pair is degraded.
	if collector.Err != nil {
		t.Errorf("Scrape error = %v with the partner down, want none", collector.Err)
	}
}

func TestHAHookAbsentIsDistinguishableFromScrapeFailure(t *testing.T) {
	// No relationships, whether the `high-availability` key is missing or its
	// list is empty, means the hook is not loaded. That must be an explicit
	// 0, not silence, or it is indistinguishable from status-get having
	// failed.
	tests := []struct {
		name   string
		status string
	}{
		{"no high-availability key", `{"pid":1,"uptime":10}`},
		{"an empty high-availability list", `{"high-availability":[]}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			collector := partAnswering(json.RawMessage(testCase.status))
			expected := `
# HELP kea_dhcp4_ha_enabled 1 when Kea reports an HA relationship, 0 when the HA hook is not loaded.
# TYPE kea_dhcp4_ha_enabled gauge
kea_dhcp4_ha_enabled 0
`

			// Act + Assert
			if err := testutil.CollectAndCompare(collector, strings.NewReader(expected), "kea_dhcp4_ha_enabled"); err != nil {
				t.Errorf("ha_enabled: %v", err)
			}
			// And the scrape itself is healthy: an absent hook is not an
			// error.
			if collector.Err != nil {
				t.Errorf("Scrape error = %v with the HA hook absent, want none", collector.Err)
			}
		})
	}
}

func TestPartnerAgeIsAbsentUntilInTouch(t *testing.T) {
	// The partner age is withheld until in-touch is true
	// (docs/explanation/metrics.md, "Partner metrics before Kea has a partner
	// state").

	// Arrange
	collector := partAnswering(json.RawMessage(`{"high-availability":[{"ha-mode":"hot-standby",
	  "ha-servers":{"local":{"role":"primary","state":"waiting","server-name":"a"},
	  "remote":{"age":0,"communication-interrupted":true,"in-touch":false,"server-name":"b"}}}]}`))
	expected := `
# HELP kea_dhcp4_ha_partner_in_touch 1 once Kea has a state for the HA partner, including unavailable after a failed heartbeat, else 0.
# TYPE kea_dhcp4_ha_partner_in_touch gauge
kea_dhcp4_ha_partner_in_touch{peer="b",relationship="a"} 0
`

	// Act + Assert
	if err := testutil.CollectAndCompare(collector, strings.NewReader(expected),
		"kea_dhcp4_ha_partner_in_touch", "kea_dhcp4_ha_partner_last_contact_seconds"); err != nil {
		t.Errorf("partner contact metrics: %v", err)
	}
}
