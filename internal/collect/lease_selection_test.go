package collect

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for lease_selection.go: which cached leases a scrape exports.

// secondaryOwner is the index of the secondary in scopeOwningRoles.
const secondaryOwner = primaryOwner + 1

// selectionLeases are the leases each selection test chooses from, each
// with the name a failure lists it by: one Kea's hash places with the
// primary, one with the secondary, and one with neither identifier.
var selectionLeases = []struct {
	lease cachedLease
	name  string
}{
	{cachedLease{peer: primaryOwner}, "the primary's"},
	{cachedLease{peer: secondaryOwner}, "the secondary's"},
	{cachedLease{peer: noLoadBalancingPeer}, "the unidentified"},
}

// everyName is the name of each of selectionLeases, in their order.
var everyName = func() []string {
	var names []string
	for _, chosen := range selectionLeases {
		names = append(names, chosen.name)
	}
	return names
}()

// selectedNames returns the names of the leases selection selects from
// selectionLeases, in their order.
func selectedNames(selection leaseSelection) []string {
	var names []string
	for _, chosen := range selectionLeases {
		if selection.selects(chosen.lease) {
			names = append(names, chosen.name)
		}
	}
	return names
}

func TestTheLeasesServedAreThoseKeasHAHookSaysThisServerServes(t *testing.T) {
	// A lease is the primary's, or in load-balancing the peer's its hash
	// names, and is exported where that peer's scope is served: so a
	// standby, a backup or a peer still waiting exports none, a peer that
	// took its partner's scope exports every lease, and load-balancing
	// peers export one share each. Without HA every lease is exported; with
	// several relationships, every lease one of them serves. A peer without
	// a name owns no scope, even one listed by that empty name.
	tests := []struct {
		name      string
		arguments func(t *testing.T) json.RawMessage
		want      []string
	}{
		{"no HA", func(t *testing.T) json.RawMessage { return keatest.Arguments(t, keatest.StatusGetNoHA) }, everyName},
		{"the hot-standby primary", func(t *testing.T) json.RawMessage { return keatest.Arguments(t, keatest.StatusGet) }, everyName},
		{"the hot-standby standby", func(t *testing.T) json.RawMessage { return keatest.Arguments(t, keatest.StatusGetStandby) }, nil},
		{"the standby with its partner down", func(t *testing.T) json.RawMessage {
			return keatest.Arguments(t, keatest.StatusGetPartnerDown)
		}, everyName},
		{"a primary still waiting", func(*testing.T) json.RawMessage { return json.RawMessage(beforeFirstHeartbeat) }, nil},
		{"the passive-backup primary", func(*testing.T) json.RawMessage { return json.RawMessage(passiveBackupPrimary) }, everyName},
		{"a backup", func(*testing.T) json.RawMessage { return json.RawMessage(backupServer) }, nil},
		{"the load-balancing primary", func(t *testing.T) json.RawMessage {
			return loadBalancingStatus(t, "primary", "kea-primary", []any{"kea-primary"}, "secondary", "kea-secondary")
		}, []string{"the primary's"}},
		{"the load-balancing secondary", func(t *testing.T) json.RawMessage {
			return loadBalancingStatus(t, "secondary", "kea-secondary", []any{"kea-secondary"}, "primary", "kea-primary")
		}, []string{"the secondary's"}},
		{"the load-balancing secondary with its partner down", func(t *testing.T) json.RawMessage {
			return loadBalancingStatus(t, "secondary", "kea-secondary", []any{"kea-primary", "kea-secondary"}, "primary", "kea-primary")
		}, []string{"the primary's", "the secondary's"}},
		{"a load-balancing partner without a name", func(t *testing.T) json.RawMessage {
			return loadBalancingStatus(t, "primary", "kea-primary", []any{"kea-primary", ""}, "secondary", "")
		}, []string{"the primary's"}},
		{"a hub serving one of its relationships", func(*testing.T) json.RawMessage { return json.RawMessage(hub) }, everyName},
		{"a scope list that is not a list", func(t *testing.T) json.RawMessage {
			return derivedStatus(t, func(arguments map[string]any) {
				keatest.HAServer(t, arguments, "local")["scopes"] = "kea-primary"
			})
		}, nil},
		{"a scope list that decodes only in part", func(t *testing.T) json.RawMessage {
			return derivedStatus(t, func(arguments map[string]any) {
				keatest.HAServer(t, arguments, "local")["scopes"] = []any{"kea-primary", 1}
			})
		}, nil},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			relationships := relationshipsOf(t, testCase.arguments(t), &collecttest.KeyRecorder{})

			// Act
			selection := servedByRelationships(relationships)

			// Assert
			if selected := selectedNames(selection); !slices.Equal(selected, testCase.want) {
				t.Errorf("selected %q, want %q", selected, testCase.want)
			}
		})
	}
}

func TestTheExportedLeasesAreTheExportsChoiceByTheRoundsReadings(t *testing.T) {
	// The all export exports every cached lease whatever the round's
	// status-get said. The active export exports the leases the HA list of
	// the round's status-get says this server serves, every lease without
	// HA, and none when no HA list was read: a server that cannot say which
	// leases it serves may have a partner serving them, and exporting them
	// would count each twice. The off export, and a value no export has,
	// export none whatever was read: an export that reads no lease, or one
	// the code does not know, fails closed rather than export every lease.
	tests := []struct {
		name      string
		export    LeaseExport
		arguments func(t *testing.T) json.RawMessage
		want      []string
	}{
		{"the all export with nothing read", leaseExportAll, nil, everyName},
		{"the all export with a standby's HA list", leaseExportAll, func(t *testing.T) json.RawMessage {
			return keatest.Arguments(t, keatest.StatusGetStandby)
		}, everyName},
		{"the active export with nothing read", leaseExportActive, nil, nil},
		{"the active export without HA", leaseExportActive, func(t *testing.T) json.RawMessage {
			return keatest.Arguments(t, keatest.StatusGetNoHA)
		}, everyName},
		{"the active export of a hot-standby primary", leaseExportActive, func(t *testing.T) json.RawMessage {
			return keatest.Arguments(t, keatest.StatusGet)
		}, everyName},
		{"the active export of a hot-standby standby", leaseExportActive, func(t *testing.T) json.RawMessage {
			return keatest.Arguments(t, keatest.StatusGetStandby)
		}, nil},
		{"the active export of a load-balancing primary", leaseExportActive, func(t *testing.T) json.RawMessage {
			return loadBalancingStatus(t, "primary", "kea-primary", []any{"kea-primary"}, "secondary", "kea-secondary")
		}, []string{"the primary's"}},
		{"the off export with nothing read", leaseExportOff, nil, nil},
		{"the off export with a primary's HA list", leaseExportOff, func(t *testing.T) json.RawMessage {
			return keatest.Arguments(t, keatest.StatusGet)
		}, nil},
		{"an export no export has, with nothing read", LeaseExport(99), nil, nil},
		{"an export no export has, with a primary's HA list", LeaseExport(99), func(t *testing.T) json.RawMessage {
			return keatest.Arguments(t, keatest.StatusGet)
		}, nil},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			readings := &roundReadings{}
			if testCase.arguments != nil {
				readings.haList = relationshipsOf(t, testCase.arguments(t), &collecttest.KeyRecorder{})
				readings.haListRead = true
			}

			// Act
			selection := exportSelection(testCase.export, readings)

			// Assert
			if selected := selectedNames(selection); !slices.Equal(selected, testCase.want) {
				t.Errorf("selected %q, want %q", selected, testCase.want)
			}
		})
	}
}

func TestTheZeroSelectionSelectsNoLease(t *testing.T) {
	// A scrape whose status-get failed selects by the zero selection: no
	// lease, since which are this server's is unknown.

	// Arrange
	var selection leaseSelection

	// Act
	selected := selectedNames(selection)

	// Assert
	if len(selected) != 0 {
		t.Errorf("the zero selection selected %q, want none", selected)
	}
}

func TestEveryLeaseSelectsEachPeersLeasesAndTheUnplaced(t *testing.T) {
	// The all export exports every cached lease, whatever peer Kea's hash
	// places it with, and one placed with none.

	// Arrange
	selection := everyLease()

	// Act
	selected := selectedNames(selection)

	// Assert
	if !slices.Equal(selected, everyName) {
		t.Errorf("selected %q, want %q", selected, everyName)
	}
}
