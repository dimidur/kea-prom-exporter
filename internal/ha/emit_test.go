package ha

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

// Tests for emit.go: which HA metrics a status payload yields, and when.

// onlyState is the set of every known HA state at 0 but current, at 1.
func onlyState(current string) map[string]float64 {
	set := map[string]float64{}
	for _, state := range states {
		set[state] = 0
	}
	set[current] = 1
	return set
}

// hub is the status-get arguments of a hub in two relationships: a list of
// {ha-servers, ha-mode} with no relationship identifier of its own, which is
// all Kea reports. The two differ in their states, ages and server names, so
// exporting one twice or dropping either is visible.
//
// It follows the constraints in CONTRIBUTING.md, "Tests without a Kea
// instance": the hub carries a different server name in each relationship,
// and both are hot-standby. Roles follow the ARM too: the central server is
// the standby in every relationship and each branch is the primary.
//
// relationship is min(local, remote): "server1" and "server3", the remote
// names here rather than the local ones. Deriving it from local would give
// server2/server4, so this payload distinguishes the two rules.
const hub = `{"high-availability":[
  {"ha-mode":"hot-standby","ha-servers":{
   "local":{"role":"standby","scopes":[],"state":"hot-standby","server-name":"server2",
            "system-time":"2026-08-02 20:04:57"},
   "remote":{"age":2,"communication-interrupted":false,"in-touch":true,
             "last-scopes":["server1"],"last-state":"hot-standby","role":"primary",
             "server-name":"server1","system-time":"2026-08-02 20:04:57",
             "clock-skew":0,"unacked-clients":0,"unacked-clients-left":0,
             "connecting-clients":0,"analyzed-packets":0}}},
  {"ha-mode":"hot-standby","ha-servers":{
   "local":{"role":"standby","scopes":["server3"],"state":"partner-down",
            "server-name":"server4","system-time":null},
   "remote":{"age":94,"communication-interrupted":true,"in-touch":true,
             "last-scopes":["server3"],"last-state":"unavailable","role":"primary",
             "server-name":"server3","system-time":null,
             "clock-skew":null,"unacked-clients":11,"unacked-clients-left":0,
             "connecting-clients":11,"analyzed-packets":13}}}]}`

// beforeFirstHeartbeat is the status-get arguments of a primary before its
// first heartbeat result: still waiting, serving no scopes, with no partner
// state, age or clock yet. Kea starts the communication timer with the HA
// service, so at Kea's default delays communication is not yet interrupted
// and nothing is counted.
const beforeFirstHeartbeat = `{"high-availability":[{"ha-mode":"hot-standby","ha-servers":{
  "local":{"role":"primary","scopes":[],"server-name":"a","state":"waiting","system-time":null},
  "remote":{"age":0,"communication-interrupted":false,"in-touch":false,
            "last-scopes":[],"last-state":"","role":"standby","server-name":"b",
            "system-time":null,"clock-skew":null,"unacked-clients":0,
            "unacked-clients-left":0,"connecting-clients":0,"analyzed-packets":0}}}]}`

// backupServer is the status-get arguments of a backup server in
// passive-backup mode, for which Kea reports no remote half.
const backupServer = `{"high-availability":[{"ha-mode":"passive-backup",
  "ha-servers":{"local":{"role":"backup","scopes":[],"state":"backup","server-name":"archive",
                         "system-time":null}}}]}`

func TestEveryHARelationshipIsExported(t *testing.T) {
	// A daemon can hold several HA relationships (hub-and-spoke), and every
	// one is exported, told apart by its labels.

	// Arrange
	collector := collectorOf(json.RawMessage(hub))
	expected := `kea_dhcp4_ha_communication_interrupted{peer="server1",relationship="server1"} 0
kea_dhcp4_ha_communication_interrupted{peer="server3",relationship="server3"} 1
kea_dhcp4_ha_partner_last_contact_seconds{peer="server1",relationship="server1"} 2
kea_dhcp4_ha_partner_last_contact_seconds{peer="server3",relationship="server3"} 94
`

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.Series(t, families, "kea_dhcp4_ha_communication_interrupted",
		"kea_dhcp4_ha_partner_last_contact_seconds"); got != expected {
		t.Errorf("multi-relationship series:\n%s\nwant:\n%s", got, expected)
	}
}

func TestEachRelationshipHasAStateSetOfItsOwn(t *testing.T) {
	// Each relationship's states are a set under its own labels, so one
	// relationship's state never reads as another's.

	// Arrange
	collector := collectorOf(json.RawMessage(hub))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	sizes := map[string]int{}
	current := map[string]string{}
	for metric := range promtest.FamilyMetrics(families, "kea_dhcp4_ha_local_state") {
		labels := promtest.Labels(metric)
		sizes[labels["relationship"]]++
		if promtest.SampleValue(metric) == 1 {
			current[labels["relationship"]] = labels["state"]
		}
	}
	if want := map[string]int{"server1": len(states), "server3": len(states)}; !maps.Equal(sizes, want) {
		t.Errorf("local_state series by relationship = %v, want %v", sizes, want)
	}
	if want := map[string]string{"server1": "hot-standby", "server3": "partner-down"}; !maps.Equal(current, want) {
		t.Errorf("local_state at 1 by relationship = %v, want %v", current, want)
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
			collector := collectorOf(keatest.Arguments(t, testCase.status))

			// The relationship label is the same string in both subtests;
			// only peer flips. That is the property being pinned.
			expected := `kea_dhcp4_ha_partner_in_touch{peer="` + testCase.wantPeer + `",relationship="kea-primary"} 1` + "\n"

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			if got := promtest.Series(t, families, "kea_dhcp4_ha_partner_in_touch"); got != expected {
				t.Errorf("%s:\n%s\nwant:\n%s", testCase.name, got, expected)
			}
		})
	}
}

func TestHAStatesAreStateSets(t *testing.T) {
	// A state is a series that turns to 1, not one that appears, so both
	// halves' states have a series for every state Kea knows, all present
	// every scrape, each labelled with its relationship. The primary
	// capture's local and partner are both hot-standby, and its relationship
	// and peer differ, so labels swapped between them show.

	// Arrange
	collector := collectorOf(keatest.Arguments(t, keatest.StatusGet))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	for _, family := range []string{"kea_dhcp4_ha_local_state", "kea_dhcp4_ha_partner_state"} {
		if got := promtest.ValuesByLabel(families, family, "state"); !maps.Equal(got, onlyState("hot-standby")) {
			t.Errorf("%s = %v, want every known state with only hot-standby at 1", family, got)
		}
		for metric := range promtest.FamilyMetrics(families, family) {
			if labels := promtest.Labels(metric); labels["relationship"] != "kea-primary" || labels["peer"] != "kea-standby" {
				t.Errorf("%s series labelled %v, want relationship kea-primary and peer kea-standby", family, labels)
			}
		}
	}
	if len(collector.Notes) != 0 {
		t.Errorf("noted %q for known states, want nothing", collector.Notes)
	}
}

func TestEveryStateKeaNamesIsAKnownState(t *testing.T) {
	// Kea's HA states (ha_service_states.cc), written out here rather than
	// read from the exporter's list, so a state missing from that list shows
	// as a noted extra series instead of passing unseen.
	keaStates := []string{
		"backup", "communication-recovery", "hot-standby", "load-balancing",
		"in-maintenance", "partner-down", "partner-in-maintenance",
		"passive-backup", "ready", "syncing", "terminated", "waiting",
		"unavailable",
	}
	for _, state := range keaStates {
		t.Run(state, func(t *testing.T) {
			// Arrange
			collector := collectorOf(keatest.DerivedArguments(t, keatest.StatusGet, func(arguments map[string]any) {
				keatest.HAServer(t, arguments, "local")["state"] = state
			}))

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			if got := promtest.FamilySize(families, "kea_dhcp4_ha_local_state"); got != len(keaStates) {
				t.Errorf("%d local_state series, want one per Kea state, %d", got, len(keaStates))
			}
			if got := promtest.ValuesByLabel(families, "kea_dhcp4_ha_local_state", "state")[state]; got != 1 {
				t.Errorf("local_state{state=%q} = %v, want 1", state, got)
			}
			if len(collector.Notes) != 0 {
				t.Errorf("noted %q for a state Kea names, want nothing", collector.Notes)
			}
		})
	}
}

func TestAnUnknownHAStateIsAnExtraSeries(t *testing.T) {
	// A state a later Kea adds shows up as its own series at 1, beside the
	// known ones at 0, and is noted with the field it came in, so it neither
	// vanishes nor reads as a known state.
	tests := []struct {
		half, key, family, noted string
	}{
		{"local", "state", "kea_dhcp4_ha_local_state", "high-availability.ha-servers.local.state=future-state"},
		{"remote", "last-state", "kea_dhcp4_ha_partner_state", "high-availability.ha-servers.remote.last-state=future-state"},
	}
	for _, testCase := range tests {
		t.Run(testCase.half, func(t *testing.T) {
			// Arrange
			collector := collectorOf(keatest.DerivedArguments(t, keatest.StatusGet, func(arguments map[string]any) {
				keatest.HAServer(t, arguments, testCase.half)[testCase.key] = "future-state"
			}))

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			if got := promtest.ValuesByLabel(families, testCase.family, "state"); !maps.Equal(got, onlyState("future-state")) {
				t.Errorf("%s = %v, want the known states at 0 and future-state at 1", testCase.family, got)
			}
			if want := (keyRecorder{testCase.noted}); !slices.Equal(collector.Notes, want) {
				t.Errorf("noted %q, want %q", collector.Notes, want)
			}
		})
	}
}

func TestAnEmptyLocalStateKeepsTheRelationshipInfo(t *testing.T) {
	// Kea reports an empty state for one it cannot name. The local state
	// then has no series, since all zeroes would claim none of the known
	// states, but the relationship itself is still there to see.

	// Arrange
	collector := collectorOf(keatest.DerivedArguments(t, keatest.StatusGet, func(arguments map[string]any) {
		keatest.HAServer(t, arguments, "local")["state"] = ""
	}))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.FamilySize(families, "kea_dhcp4_ha_local_state"); got != 0 {
		t.Errorf("%d local_state series for an empty state, want none", got)
	}
	if got := promtest.FamilySize(families, "kea_dhcp4_ha_relationship_info"); got != 1 {
		t.Errorf("%d relationship_info series, want 1", got)
	}
}

func TestRoleAndModeAreInTheRelationshipInfo(t *testing.T) {
	// Mode and roles come from the configuration and change only with it,
	// so they are info, kept off the state series so a state series stays
	// the same across a role change. A server with no partner has an empty
	// partner role.
	tests := []struct {
		name     string
		status   json.RawMessage
		expected string
	}{
		{"the primary of a hot-standby pair", keatest.Arguments(t, keatest.StatusGet),
			`kea_dhcp4_ha_relationship_info{mode="hot-standby",partner_role="standby",peer="kea-standby",relationship="kea-primary",role="primary"} 1` + "\n"},
		{"a backup server", json.RawMessage(backupServer),
			`kea_dhcp4_ha_relationship_info{mode="passive-backup",partner_role="",peer="archive",relationship="archive",role="backup"} 1` + "\n"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			collector := collectorOf(testCase.status)

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			if got := promtest.Series(t, families, "kea_dhcp4_ha_relationship_info"); got != testCase.expected {
				t.Errorf("relationship info:\n%s\nwant:\n%s", got, testCase.expected)
			}
		})
	}
}

func TestPartnerStateIsOmittedWhenKeaReportsItEmpty(t *testing.T) {
	// Kea reports last-state:"" until it has a state for the partner
	// (docs/explanation/metrics.md, "Partner metrics before Kea has a partner
	// state"). A set of all zeroes would claim the partner is in none of the
	// known states, so the family is withheld instead.

	// Arrange
	collector := collectorOf(json.RawMessage(beforeFirstHeartbeat))

	// Act
	got := testutil.CollectAndCount(collector, "kea_dhcp4_ha_partner_state")

	// Assert
	if got != 0 {
		t.Errorf("kea_dhcp4_ha_partner_state emitted %d series for a never-contacted partner, want none", got)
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
	collector := collectorOf(keatest.Arguments(t, keatest.StatusGetPartnerDown))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_ha_partner_state", "state"); !maps.Equal(got, onlyState("unavailable")) {
		t.Errorf("partner_state = %v, want only unavailable at 1", got)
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
	collector := collectorOf(json.RawMessage(backupServer))
	partnerMetrics := append([]string{
		"kea_dhcp4_ha_partner_in_touch",
		"kea_dhcp4_ha_partner_state",
		"kea_dhcp4_ha_communication_interrupted",
		"kea_dhcp4_ha_partner_last_contact_seconds",
	}, partnerNumberFamilies()...)

	// Act
	families := promtest.Gather(t, collector)

	// Assert: local state present and labelled by the local name...
	for metric := range promtest.FamilyMetrics(families, "kea_dhcp4_ha_local_state") {
		if labels := promtest.Labels(metric); labels["relationship"] != "archive" || labels["peer"] != "archive" {
			t.Errorf("local_state series labelled %v, want relationship and peer archive", labels)
		}
	}
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_ha_local_state", "state"); !maps.Equal(got, onlyState("backup")) {
		t.Errorf("local_state = %v, want only backup at 1", got)
	}
	// ...and every partner metric absent rather than zero.
	for _, name := range partnerMetrics {
		if got := promtest.FamilySize(families, name); got != 0 {
			t.Errorf("%s emitted %d series with no partner configured, want none", name, got)
		}
	}
}

func TestPartnerDownIsReported(t *testing.T) {
	// kea_dhcp4_ha_communication_interrupted is the metric people alert on,
	// and the other tests only ever see it at 0, so a constant 0 in its place
	// would pass them. A partner-down pair cannot be captured without
	// breaking production DHCP, so this is the live standby capture moved to
	// partner-down, per the capture carve-out in CONTRIBUTING: interrupted
	// communication, and the values Kea's failover path leaves. Kea nulls the
	// clock skew and both system times once the partner is unavailable, and a
	// standby fails over under the default max-unacked-clients of 10 only once
	// more than 10 clients go unacked, so it reports at least 11 unacked and
	// connecting clients (this fixture: 11, the fewest that fail over), at
	// least as many analyzed packets, and none left.

	// Arrange
	collector := collectorOf(keatest.Arguments(t, keatest.StatusGetPartnerDown))
	partner := map[string]float64{"kea-primary": 1}
	age := map[string]float64{"kea-primary": 73}

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_ha_communication_interrupted", "peer"); !maps.Equal(got, partner) {
		t.Errorf("communication_interrupted by peer = %v, want %v", got, partner)
	}
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_ha_partner_last_contact_seconds", "peer"); !maps.Equal(got, age) {
		t.Errorf("partner_last_contact_seconds by peer = %v, want %v", got, age)
	}
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_ha_local_state", "state"); !maps.Equal(got, onlyState("partner-down")) {
		t.Errorf("local_state = %v, want only partner-down at 1", got)
	}
	// Losing the partner is not a failed reading: the exporter is fine and the
	// HA metrics are precisely how whoever runs it learns the pair is degraded.
	if collector.Err != nil {
		t.Errorf("Emit error = %v with the partner down, want none", collector.Err)
	}
}

func TestPartnerAgeIsAbsentUntilInTouch(t *testing.T) {
	// The partner age is withheld until in-touch is true
	// (docs/explanation/metrics.md, "Partner metrics before Kea has a partner
	// state").

	// Arrange
	collector := collectorOf(json.RawMessage(beforeFirstHeartbeat))
	expected := `kea_dhcp4_ha_partner_in_touch{peer="b",relationship="a"} 0` + "\n"

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.Series(t, families, "kea_dhcp4_ha_partner_in_touch",
		"kea_dhcp4_ha_partner_last_contact_seconds"); got != expected {
		t.Errorf("partner contact series:\n%s\nwant:\n%s", got, expected)
	}
}

// clockSkewFamily is the family of the partner's clock skew.
const clockSkewFamily = "kea_dhcp4_ha_partner_clock_skew_seconds"

// partnerNumberFields are the partner's clock skew and failure-detection
// counts: each field of the partner's half and the family it is exported as.
var partnerNumberFields = []struct{ field, family string }{
	{"clock-skew", clockSkewFamily},
	{"unacked-clients", "kea_dhcp4_ha_partner_unacked_clients"},
	{"unacked-clients-left", "kea_dhcp4_ha_partner_unacked_clients_left"},
	{"connecting-clients", "kea_dhcp4_ha_partner_connecting_clients"},
	{"analyzed-packets", "kea_dhcp4_ha_partner_analyzed_packets"},
}

// partnerNumberFamilies returns the families of partnerNumberFields.
func partnerNumberFamilies() []string {
	families := make([]string, 0, len(partnerNumberFields))
	for _, number := range partnerNumberFields {
		families = append(families, number.family)
	}
	return families
}

// partnerEdited returns the primary's capture with edit applied to the
// partner's half of its one relationship.
func partnerEdited(t *testing.T, edit func(partner map[string]any)) json.RawMessage {
	t.Helper()
	return keatest.DerivedArguments(t, keatest.StatusGet, func(arguments map[string]any) {
		edit(keatest.HAServer(t, arguments, "remote"))
	})
}

func TestPartnerNumbersAreReported(t *testing.T) {
	// A healthy pair reports every failure-detection count at 0 and a
	// measured skew of 0; each is still a series, so a dashboard sees 0
	// rather than a gap.

	// Arrange
	collector := collectorOf(keatest.Arguments(t, keatest.StatusGet))
	zero := map[string]float64{"kea-standby": 0}

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	for _, family := range partnerNumberFamilies() {
		if got := promtest.ValuesByLabel(families, family, "peer"); !maps.Equal(got, zero) {
			t.Errorf("%s by peer = %v, want %v", family, got, zero)
		}
	}
}

func TestPartnerDownReportsItsFailureDetectionCounts(t *testing.T) {
	// A standby that took over reports the clients it found unacked, the
	// packets it analysed to decide, and none left, and Kea stops measuring
	// the skew of a partner it cannot reach: a null skew is left out, not
	// counted as a field the exporter cannot read.

	// Arrange
	collector := collectorOf(keatest.Arguments(t, keatest.StatusGetPartnerDown))
	want := map[string]float64{
		"kea_dhcp4_ha_partner_unacked_clients":      11,
		"kea_dhcp4_ha_partner_unacked_clients_left": 0,
		"kea_dhcp4_ha_partner_connecting_clients":   11,
		"kea_dhcp4_ha_partner_analyzed_packets":     14,
	}

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	for family, value := range want {
		if got := promtest.ValuesByLabel(families, family, "peer"); !maps.Equal(got, map[string]float64{"kea-primary": value}) {
			t.Errorf("%s by peer = %v, want kea-primary at %v", family, got, value)
		}
	}
	if got := promtest.FamilySize(families, clockSkewFamily); got != 0 {
		t.Errorf("%s has %d series while Kea reports the skew as null, want none", clockSkewFamily, got)
	}
	if len(collector.Notes) != 0 {
		t.Errorf("noted %q for a partner Kea reports as down, want nothing", collector.Notes)
	}
}

func TestUnackedClientsLeftCountsDownWhileCommunicationIsInterrupted(t *testing.T) {
	// While communication is interrupted Kea counts down to its failure
	// detection: max-unacked-clients, 10 by default, minus the clients left
	// unanswered, plus one. Every capture reports 0 here, so a constant 0
	// would pass every other test. Only a peer that does not serve the
	// partner's traffic counts it, so this is the standby's view of a
	// primary gone silent: its heartbeats fail, so Kea records the partner
	// as unavailable and clears the skew, and 4 clients have gone
	// unanswered, short of a failover.

	// Arrange
	collector := collectorOf(keatest.DerivedArguments(t, keatest.StatusGetStandby, func(arguments map[string]any) {
		keatest.HAServer(t, arguments, "local")["system-time"] = nil
		partner := keatest.HAServer(t, arguments, "remote")
		partner["communication-interrupted"] = true
		partner["age"] = 60
		partner["last-state"] = "unavailable"
		partner["clock-skew"] = nil
		partner["system-time"] = nil
		partner["unacked-clients"] = 4
		partner["connecting-clients"] = 4
		partner["analyzed-packets"] = 6
		partner["unacked-clients-left"] = 7
	}))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_ha_partner_unacked_clients_left", "peer"); !maps.Equal(got, map[string]float64{"kea-primary": 7}) {
		t.Errorf("unacked_clients_left by peer = %v, want kea-primary at 7", got)
	}
}

func TestClockSkewIsSigned(t *testing.T) {
	// The skew is the partner's clock minus this server's, so its sign says
	// which clock is ahead; an alert takes its absolute value. Kea reports
	// both clocks beside it, so the partner's reads 42 s behind this one's.

	// Arrange
	collector := collectorOf(partnerEdited(t, func(partner map[string]any) {
		partner["clock-skew"] = -42
		partner["system-time"] = "2026-08-02 20:04:15"
	}))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.ValuesByLabel(families, clockSkewFamily, "peer"); !maps.Equal(got, map[string]float64{"kea-standby": -42}) {
		t.Errorf("%s by peer = %v, want kea-standby at -42", clockSkewFamily, got)
	}
}

func TestPartnerNumbersWaitForAPartnerState(t *testing.T) {
	// The clock skew and the failure-detection counts are gated with the
	// partner age, so the partner's series appear together
	// (docs/explanation/metrics.md, "Partner metrics before Kea has a partner
	// state"). Kea is out of touch only before its first heartbeat result,
	// when it reports age 0, no state and no skew, but writes the counts all
	// the same.

	// Arrange
	collector := collectorOf(json.RawMessage(beforeFirstHeartbeat))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	for _, family := range partnerNumberFamilies() {
		if got := promtest.FamilySize(families, family); got != 0 {
			t.Errorf("%s has %d series before Kea has a partner state, want none", family, got)
		}
	}
}

func TestAMalformedPartnerNumberCostsOnlyItself(t *testing.T) {
	// The clock skew or a count that Kea reports in a shape the exporter
	// cannot read is left out and noted under its own path, and the
	// partner's other metrics are still exported.
	for _, testCase := range partnerNumberFields {
		t.Run(testCase.field, func(t *testing.T) {
			// Arrange
			collector := collectorOf(partnerEdited(t, func(partner map[string]any) { partner[testCase.field] = "x" }))
			others := []string{
				"kea_dhcp4_ha_partner_last_contact_seconds",
				"kea_dhcp4_ha_partner_in_touch",
				"kea_dhcp4_ha_partner_state",
				"kea_dhcp4_ha_communication_interrupted",
			}
			for _, family := range partnerNumberFamilies() {
				if family != testCase.family {
					others = append(others, family)
				}
			}

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			if got := promtest.FamilySize(families, testCase.family); got != 0 {
				t.Errorf("%s has %d series for a malformed value, want none", testCase.family, got)
			}
			for _, family := range others {
				if got := promtest.FamilySize(families, family); got == 0 {
					t.Errorf("%s has no series beside a malformed %s, want it exported", family, testCase.field)
				}
			}
			if want := (keyRecorder{"high-availability.ha-servers.remote." + testCase.field}); !slices.Equal(collector.Notes, want) {
				t.Errorf("noted %q, want %q", collector.Notes, want)
			}
			if collector.Err != nil {
				t.Errorf("Emit error = %v for a malformed %s, want none", collector.Err, testCase.field)
			}
		})
	}
}
