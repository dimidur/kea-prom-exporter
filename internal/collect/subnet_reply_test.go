package collect

import (
	"encoding/json"
	"errors"
	"net/netip"
	"reflect"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for subnet_reply.go: what subnet4-list and subnet4-get answer about
// Kea's subnets.

func TestASubnetListGivesEachSubnetsIDPrefixAndNetwork(t *testing.T) {
	// subnet4-list is the only subnet_cmds reply that names a subnet's
	// shared network, writing null outside one, and it has no user-context;
	// a subnet listed with the wrong network would join the wrong network's
	// alerts.

	// Arrange
	arguments := keatest.Arguments(t, keatest.Subnet4List321)

	// Act
	subnets, err := decodeSubnetList(arguments)

	// Assert
	want := []subnetIdentity{
		{id: 1, prefix: netip.MustParsePrefix("192.0.2.0/24")},
		{id: 2, prefix: netip.MustParsePrefix("198.18.0.0/20")},
		{id: 3, prefix: netip.MustParsePrefix("203.0.113.0/26"), network: "compat-net"},
		{id: 4, prefix: netip.MustParsePrefix("203.0.113.64/26"), network: "compat-net"},
	}
	if err != nil || !reflect.DeepEqual(subnets, want) {
		t.Errorf("decodeSubnetList = %+v, %v; want %+v", subnets, err, want)
	}
}

func TestASubnetDetailCarriesOnlyTheSubnetsOwnUserContext(t *testing.T) {
	// The user-context labels come from subnet4-get: a subnet's own context
	// as Kea wrote it, a comment among it, none for a subnet without one,
	// and never its shared network's, which subnet4-get does not carry; a
	// label taken from the wrong place would describe the wrong subnet.
	tests := []struct {
		name        string
		capture     string
		wantID      uint32
		wantPrefix  string
		wantContext map[string]any
	}{
		{"a subnet with user-context", keatest.Subnet4Get321, 1, "192.0.2.0/24", map[string]any{
			"owner": map[string]any{"team": "compat"}, "rack-id": "r1", "rack.id": "r2", "site": "lab", "vlan": json.Number("30"),
		}},
		{"a subnet without", keatest.Subnet4GetNoContext321, 2, "198.18.0.0/20", nil},
		{"a subnet in a shared network", keatest.Subnet4GetInNetwork321, 3, "203.0.113.0/26", map[string]any{
			"comment": "first in network",
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			arguments := keatest.Arguments(t, testCase.capture)

			// Act
			detail, err := readSubnetDetail(arguments)

			// Assert
			if err != nil || !detail.found {
				t.Fatalf("readSubnetDetail = found %v, %v; want found, nil", detail.found, err)
			}
			subnet := detail.subnet
			if subnet.id != testCase.wantID || subnet.prefix.String() != testCase.wantPrefix || subnet.network != "" {
				t.Errorf("read subnet %d, %s in network %q; want %d, %s in none",
					subnet.id, subnet.prefix, subnet.network, testCase.wantID, testCase.wantPrefix)
			}
			if context := decodedContext(t, subnet.context); !reflect.DeepEqual(context, testCase.wantContext) {
				t.Errorf("read user-context %v, want %v", context, testCase.wantContext)
			}
		})
	}
}

func TestASubnetKeaDoesNotHaveIsReadAsGone(t *testing.T) {
	// A subnet removed between subnet4-list and its subnet4-get is answered
	// with no arguments; that is a configuration change, not a failure, so
	// it must not fail the refresh.

	// Arrange
	arguments := keatest.Arguments(t, keatest.Subnet4GetMissing321)

	// Act
	detail, err := readSubnetDetail(arguments)

	// Assert
	if detail.found || err != nil {
		t.Errorf("readSubnetDetail = found %v, %v; want not found, nil", detail.found, err)
	}
}

func TestASubnetDetailOfNoSubnetOrSeveralCannotBeRead(t *testing.T) {
	// subnet4-get asks for one subnet; a reply holding none or several
	// cannot be matched to the subnet asked for, so it fails rather than
	// lend one subnet another's user-context.
	tests := []struct {
		name string
		edit func(arguments map[string]any)
	}{
		{"no subnet", func(arguments map[string]any) { arguments["subnet4"] = []any{} }},
		{"two subnets", func(arguments map[string]any) {
			subnets := arguments["subnet4"].([]any)
			arguments["subnet4"] = append(subnets, subnets[0])
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			reply := keatest.DerivedArguments(t, keatest.Subnet4Get321, testCase.edit)

			// Act
			err := readDetailError(reply)

			// Assert
			if !errors.Is(err, errNotOneSubnet) {
				t.Errorf("readSubnetDetail failed with %v, want errNotOneSubnet", err)
			}
		})
	}
}

func TestASubnetReplyOfTheWrongShapeCannotBeRead(t *testing.T) {
	// A reply whose subnets are not the list Kea writes is one this
	// exporter does not understand, and is reported as the decoder's own
	// error, not read as no subnets.
	tests := []struct {
		name    string
		decode  func(json.RawMessage) error
		capture string
		list    string
	}{
		{"subnet4-list", errorOf(decodeSubnetList), keatest.Subnet4List321, "subnets"},
		{"subnet4-get", readDetailError, keatest.Subnet4Get321, "subnet4"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			reply := keatest.DerivedArguments(t, testCase.capture, func(arguments map[string]any) {
				arguments[testCase.list] = "not a list"
			})

			// Act
			err := testCase.decode(reply)

			// Assert
			var typeErr *json.UnmarshalTypeError
			if !errors.As(err, &typeErr) {
				t.Errorf("decoding failed with %v, want a *json.UnmarshalTypeError", err)
			}
		})
	}
}
