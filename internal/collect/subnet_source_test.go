package collect

import (
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for subnet_source.go: which way subnet identity is read, by what Kea
// offers.

// listedIn returns the commands the list-commands capture called name
// lists, failing the test if they cannot be decoded.
func listedIn(t *testing.T, name string) []string {
	t.Helper()
	listed, err := unmarshal[[]string](keatest.Arguments(t, name))
	if err != nil {
		t.Fatalf("decode the commands %s lists: %v", name, err)
	}
	return listed
}

// listedWithout returns the commands the list-commands capture called name
// lists, without, when it is not empty: a listing derived from the capture
// for a Kea that lacks that one command.
func listedWithout(t *testing.T, name, without string) []string {
	t.Helper()
	return slices.DeleteFunc(listedIn(t, name), func(command string) bool { return command == without })
}

func TestSubnetIdentityIsReadTheWayKeaOffers(t *testing.T) {
	// subnet4-list and subnet4-get exist only while the subnet_cmds hook is
	// loaded, and only subnet4-get carries user-context; config-get, which
	// returns Kea's whole configuration, secrets included, is read only when
	// they cannot give what is wanted.
	tests := []struct {
		name        string
		capture     string
		without     string
		wantContext bool
		want        subnetSource
	}{
		{"the hook, no user-context", keatest.ListCommands321, "", false, subnetSourceList},
		{"the hook, user-context", keatest.ListCommands321, "", true, subnetSourceListAndDetail},
		{"no hook, no user-context", keatest.ListCommandsNoSubnetCmds321, "", false, subnetSourceConfig},
		{"no hook, user-context", keatest.ListCommandsNoSubnetCmds321, "", true, subnetSourceConfig},
		{"subnet4-list without subnet4-get, user-context", keatest.ListCommands321, cmdSubnet4Get, true, subnetSourceConfig},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			listed := listedWithout(t, testCase.capture, testCase.without)

			// Act
			source := chooseSubnetSource(listed, testCase.wantContext)

			// Assert
			if source != testCase.want {
				t.Errorf("chooseSubnetSource = %v, want %v", source, testCase.want)
			}
		})
	}
}

func TestTheWayChosenIsAlwaysOneOfThePossibleWays(t *testing.T) {
	// The scraper declares the commands of the possible ways once, when it
	// is built, while the way is chosen in each round from what
	// list-commands lists, which changes when the hook is loaded or
	// unloaded. A way chosen outside the possible ones would send a command
	// never declared, failing every read on such a Kea, as subnet4-get
	// without user-context, or lose the user-context asked for, as
	// subnet4-list alone with it. The listings without one subnet command
	// are derived from the hooked capture.
	tests := []struct {
		name        string
		capture     string
		without     string
		wantContext bool
	}{
		{"the hook, no user-context", keatest.ListCommands321, "", false},
		{"the hook, user-context", keatest.ListCommands321, "", true},
		{"no hook, no user-context", keatest.ListCommandsNoSubnetCmds321, "", false},
		{"no hook, user-context", keatest.ListCommandsNoSubnetCmds321, "", true},
		{"subnet4-list alone, no user-context", keatest.ListCommands321, cmdSubnet4Get, false},
		{"subnet4-list alone, user-context", keatest.ListCommands321, cmdSubnet4Get, true},
		{"subnet4-get alone, no user-context", keatest.ListCommands321, cmdSubnet4List, false},
		{"subnet4-get alone, user-context", keatest.ListCommands321, cmdSubnet4List, true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			listed := listedWithout(t, testCase.capture, testCase.without)
			possible := possibleSubnetSources(testCase.wantContext)

			// Act
			source := chooseSubnetSource(listed, testCase.wantContext)

			// Assert
			if !slices.Contains(possible, source) {
				t.Errorf("chooseSubnetSource = %v, not one of the possible ways %v", source, possible)
			}
		})
	}
}

func TestASubnetSourceIsNamedByTheCommandsItReads(t *testing.T) {
	// A source is named by the commands it reads subnet identity with, so
	// whoever reads the name knows where the exporter's identity comes from,
	// and a source not yet chosen reads as none rather than as one of them.
	tests := []struct {
		name   string
		source subnetSource
		want   string
	}{
		{"none chosen", subnetSource(0), "none"},
		{"the list", subnetSourceList, "subnet4-list"},
		{"the list and detail", subnetSourceListAndDetail, "subnet4-list and subnet4-get"},
		{"the configuration", subnetSourceConfig, "config-get"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			source := testCase.source

			// Act
			name := source.String()

			// Assert
			if name != testCase.want {
				t.Errorf("String = %q, want %q", name, testCase.want)
			}
		})
	}
}
