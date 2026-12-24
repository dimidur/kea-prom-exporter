package collect

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for subnet_config.go: what Kea's configuration says about its
// subnets, and the hash of that configuration.

// capturedConfigHash is the hash of the configuration both the config-get
// and the config-hash-get capture were taken from.
const capturedConfigHash = "6DA0334766BFF3F6B7BB71CC8EC8C846F65E2C07EFC33C99F22F73D6CFE35751"

func TestTheConfigurationGivesEverySubnetInItsNetworkWithItsHash(t *testing.T) {
	// Without the subnet_cmds hook, config-get is where identity comes
	// from: a subnet in a shared network is configured inside it, so its
	// network is the one it sits in, and the whole hash is kept, so that
	// config-hash-get can later tell a change without reading the whole
	// configuration again. A network's own user-context is not its
	// subnets'.

	// Arrange
	arguments := keatest.Arguments(t, keatest.ConfigGet321)

	// Act
	config, err := decodeConfigSubnets(arguments)

	// Assert
	if err != nil || config.hash != capturedConfigHash {
		t.Fatalf("decodeConfigSubnets = hash %q, %v; want %q, nil", config.hash, err, capturedConfigHash)
	}
	type identity struct {
		id      uint32
		prefix  string
		network string
		context map[string]any
	}
	want := []identity{
		{1, "192.0.2.0/24", "", map[string]any{
			"owner": map[string]any{"team": "compat"}, "rack-id": "r1", "rack.id": "r2", "site": "lab", "vlan": json.Number("30"),
		}},
		{2, "198.18.0.0/20", "", nil},
		{3, "203.0.113.0/26", "compat-net", map[string]any{"comment": "first in network"}},
		{4, "203.0.113.64/26", "compat-net", nil},
	}
	var identities []identity
	for _, subnet := range config.subnets {
		identities = append(identities, identity{subnet.id, subnet.prefix.String(), subnet.network, decodedContext(t, subnet.context)})
	}
	if !reflect.DeepEqual(identities, want) {
		t.Errorf("read %+v, want %+v", identities, want)
	}
}

func TestTheConfigurationHashIsReadWhole(t *testing.T) {
	// The hash is compared with the one cached to decide whether identity
	// is read again; a hash cut short or changed would hide a configuration
	// change or force a needless read of the whole configuration.

	// Arrange
	arguments := keatest.Arguments(t, keatest.ConfigHashGet321)

	// Act
	hash, err := decodeConfigHash(arguments)

	// Assert
	if err != nil || hash != capturedConfigHash {
		t.Errorf("decodeConfigHash = %q, %v; want %q, nil", hash, err, capturedConfigHash)
	}
}

func TestAConfigurationReplyWithoutAHashCannotBeRead(t *testing.T) {
	// Without a hash, one configuration cannot be told from the next, and
	// an empty hash would match another empty one and hide a change, so the
	// reply fails.
	tests := []struct {
		name    string
		decode  func(json.RawMessage) error
		capture string
	}{
		{"config-get", errorOf(decodeConfigSubnets), keatest.ConfigGet321},
		{"config-hash-get", errorOf(decodeConfigHash), keatest.ConfigHashGet321},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			reply := keatest.DerivedArguments(t, testCase.capture, func(arguments map[string]any) {
				delete(arguments, "hash")
			})

			// Act
			err := testCase.decode(reply)

			// Assert
			if !errors.Is(err, errNoConfigHash) {
				t.Errorf("decoding failed with %v, want errNoConfigHash", err)
			}
		})
	}
}

func TestAConfigurationReplyOfTheWrongShapeCannotBeRead(t *testing.T) {
	// A hash that is not the string Kea writes is a reply this exporter
	// does not understand, reported as the decoder's own error rather than
	// compared as some other hash.
	tests := []struct {
		name    string
		decode  func(json.RawMessage) error
		capture string
	}{
		{"config-get", errorOf(decodeConfigSubnets), keatest.ConfigGet321},
		{"config-hash-get", errorOf(decodeConfigHash), keatest.ConfigHashGet321},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			reply := keatest.DerivedArguments(t, testCase.capture, func(arguments map[string]any) {
				arguments["hash"] = 1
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
