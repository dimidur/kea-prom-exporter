package ha

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/scrape/scrapetest"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

// Tests for identity.go: the labels that identify a relationship's series.

func TestIdentityDerivesLabelsFromWhicheverNamesKeaGave(t *testing.T) {
	// The capture-based tests only reach the arms of identity where Kea names
	// both servers, because a healthy Kea always does. The arms for a missing
	// name are reached nowhere else, so they are pinned here, one row each.
	named := func(local, remote string) relationship {
		var entry relationship
		entry.HAServers.Local.ServerName = local
		if remote != "-" {
			entry.HAServers.Remote = &partnerServer{ServerName: remote}
		}
		return entry
	}
	cases := []struct {
		name              string
		local, remote     string // remote "-" means Kea omitted the block
		wantRel, wantPeer string
	}{
		{"local sorts first", "alpha", "zulu", "alpha", "zulu"},
		{"remote sorts first", "zulu", "alpha", "alpha", "alpha"},
		// No remote block, as on a backup server (see partnerServer in
		// payload.go): the local name is the only one.
		{"remote block omitted", "solo", "-", "solo", "solo"},
		// A remote block present but unnamed must behave like an omitted one.
		// Falling through instead would yield min("solo", "") == "", which
		// labels a perfectly well-named relationship with an empty string.
		{"remote present but unnamed", "solo", "", "solo", "solo"},
		// The mirror: only the partner is named. min would again pick "".
		{"local unnamed", "", "partner", "partner", "partner"},
		{"nothing named at all", "", "", "", ""},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			entry := named(testCase.local, testCase.remote)

			// Act
			got := entry.identity()

			// Assert
			if got.relationship != testCase.wantRel || got.peer != testCase.wantPeer {
				t.Errorf("identity() = (%q, %q), want (%q, %q)",
					got.relationship, got.peer, testCase.wantRel, testCase.wantPeer)
			}
		})
	}
}

func TestCollidingIdentitiesStayDistinct(t *testing.T) {
	// Kea refuses a configuration that would produce these inputs, but they
	// are defended against anyway (docs/explanation/metrics.md, "Defensive
	// choices"). Each subtest is a distinct way two relationships can arrive
	// at the same label pair. A registry fails a whole scrape on a duplicate
	// series, so a collision here would cost every metric of the scrape, not
	// only HA's.
	cases := []struct {
		name   string
		status string
		// The expected kea_dhcp4_ha_partner_last_contact_seconds series, and
		// the expected kea_dhcp4_ha_local_state_info series.
		want, wantLocal string
	}{
		{
			// Both unnamed everywhere.
			name: "no names at all",
			status: `{"high-availability":[
			  {"ha-mode":"hot-standby","ha-servers":{"local":{"role":"primary","state":"hot-standby"},
			   "remote":{"age":1,"communication-interrupted":false,"in-touch":true}}},
			  {"ha-mode":"hot-standby","ha-servers":{"local":{"role":"primary","state":"waiting"},
			   "remote":{"age":2,"communication-interrupted":false,"in-touch":true}}}]}`,
			want: `kea_dhcp4_ha_partner_last_contact_seconds{peer="",relationship=""} 1
kea_dhcp4_ha_partner_last_contact_seconds{peer="",relationship="#1"} 2`,
		},
		{
			// Named locally, no remote half: both fall back to the same local
			// name. This is the shape the fallback misses if it only handles
			// the wholly-unnamed case.
			name: "same local name, remote omitted",
			status: `{"high-availability":[
			  {"ha-mode":"passive-backup","ha-servers":{"local":{"role":"backup","state":"backup","server-name":"hub"}}},
			  {"ha-mode":"passive-backup","ha-servers":{"local":{"role":"backup","state":"backup","server-name":"hub"}}}]}`,
			// No partner half, so no partner_last_contact series exists to
			// compare; the local-state metric carries the disambiguation.
			wantLocal: `kea_dhcp4_ha_local_state_info{mode="passive-backup",peer="hub",relationship="hub",role="backup",state="backup"} 1
kea_dhcp4_ha_local_state_info{mode="passive-backup",peer="hub",relationship="hub#1",role="backup",state="backup"} 1`,
		},
		{
			// A suffixed identity that collides in turn, which is the only
			// input where the suffix loop iterates more than once. With a
			// plain `if` instead of the loop, entries 2 and 3 both land on
			// "x#2" and Gather dies, so this is what stops the loop being
			// decorative. Entry 2 is named "x#2" outright, which is a legal
			// Kea server name.
			name: "a suffix that collides in turn",
			status: `{"high-availability":[
			  {"ha-mode":"hot-standby","ha-servers":{"local":{"role":"primary","state":"hot-standby","server-name":"x"},
			   "remote":{"age":1,"communication-interrupted":false,"in-touch":true,"server-name":"zz"}}},
			  {"ha-mode":"hot-standby","ha-servers":{"local":{"role":"primary","state":"hot-standby","server-name":"x#2"},
			   "remote":{"age":2,"communication-interrupted":false,"in-touch":true,"server-name":"zz"}}},
			  {"ha-mode":"hot-standby","ha-servers":{"local":{"role":"primary","state":"hot-standby","server-name":"x"},
			   "remote":{"age":3,"communication-interrupted":false,"in-touch":true,"server-name":"zz"}}}]}`,
			want: `kea_dhcp4_ha_partner_last_contact_seconds{peer="zz",relationship="x"} 1
kea_dhcp4_ha_partner_last_contact_seconds{peer="zz",relationship="x#2"} 2
kea_dhcp4_ha_partner_last_contact_seconds{peer="zz",relationship="x#3"} 3`,
		},
		{
			// No collision here at all: this pins that the fallback is NOT
			// positional. A list-index fallback would collide head-on with a
			// server genuinely called "0", which is a name Kea accepts.
			name: "a server actually named 0",
			status: `{"high-availability":[
			  {"ha-mode":"hot-standby","ha-servers":{"local":{"role":"primary","state":"hot-standby"},
			   "remote":{"age":1,"communication-interrupted":false,"in-touch":true}}},
			  {"ha-mode":"hot-standby","ha-servers":{"local":{"role":"primary","state":"hot-standby","server-name":"0"},
			   "remote":{"age":2,"communication-interrupted":false,"in-touch":true,"server-name":"0"}}}]}`,
			want: `kea_dhcp4_ha_partner_last_contact_seconds{peer="",relationship=""} 1
kea_dhcp4_ha_partner_last_contact_seconds{peer="0",relationship="0"} 2`,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			collector := partAnswering(json.RawMessage(testCase.status))
			partner := "\n# HELP kea_dhcp4_ha_partner_last_contact_seconds Seconds since this peer's last successful heartbeat to the HA partner, or since the HA service started if none has succeeded. Absent until Kea has a state for the partner.\n" +
				"# TYPE kea_dhcp4_ha_partner_last_contact_seconds gauge\n" + testCase.want + "\n"
			local := "\n# HELP kea_dhcp4_ha_local_state_info HA state of this peer (info-metric; value always 1; state in label).\n" +
				"# TYPE kea_dhcp4_ha_local_state_info gauge\n" + testCase.wantLocal + "\n"

			// Act + Assert: the whole set gathers, which a duplicate series
			// fails, whichever HA metric it is in...
			scrapetest.Gather(t, collector)
			// ...and the series land where the comments say they do.
			if testCase.want != "" {
				if err := testutil.CollectAndCompare(collector, strings.NewReader(partner),
					"kea_dhcp4_ha_partner_last_contact_seconds"); err != nil {
					t.Errorf("colliding identities: %v", err)
				}
			}
			if testCase.wantLocal != "" {
				if err := testutil.CollectAndCompare(collector, strings.NewReader(local),
					"kea_dhcp4_ha_local_state_info"); err != nil {
					t.Errorf("colliding identities (local state): %v", err)
				}
			}
		})
	}
}
