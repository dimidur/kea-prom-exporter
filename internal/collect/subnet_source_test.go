package collect

import (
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

func TestSubnetIdentityIsReadTheWayKeaOffers(t *testing.T) {
	// subnet4-list and subnet4-get exist only while the subnet_cmds hook is
	// loaded, and only subnet4-get carries user-context; config-get, which
	// returns Kea's whole configuration, secrets included, is read only when
	// they cannot give what is wanted.
	tests := []struct {
		name        string
		capture     string
		listed      []string
		wantContext bool
		want        subnetSource
	}{
		{"the hook, no user-context", keatest.ListCommands321, nil, false, subnetSourceList},
		{"the hook, user-context", keatest.ListCommands321, nil, true, subnetSourceListAndDetail},
		{"no hook, no user-context", keatest.ListCommandsNoSubnetCmds321, nil, false, subnetSourceConfig},
		{"no hook, user-context", keatest.ListCommandsNoSubnetCmds321, nil, true, subnetSourceConfig},
		{"subnet4-list without subnet4-get, user-context", "", []string{cmdSubnet4List}, true, subnetSourceConfig},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			listed := testCase.listed
			if testCase.capture != "" {
				listed = listedIn(t, testCase.capture)
			}

			// Act
			source := chooseSubnetSource(listed, testCase.wantContext)

			// Assert
			if source != testCase.want {
				t.Errorf("chooseSubnetSource = %v, want %v", source, testCase.want)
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
