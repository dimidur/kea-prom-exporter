//go:build compat

package main

// The compatibility check of Kea's subnet commands and configuration
// replies, on a Kea with the subnet_cmds hook and on one without it. Each
// property is a subtest; the replies are saved to the test's
// t.ArtifactDir(), formatted as fixtures, for captures to be taken from.

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea"
)

// subnetCommandsHook is the hook library that provides Kea's subnet
// commands.
const subnetCommandsHook = "libdhcp_subnet_cmds.so"

// subnetMissing is an ID no subnet of keaConfig has.
const subnetMissing = 999

// keaSubnet is a subnet as these tests compare it: its ID, prefix, shared
// network ("" for none) and user context (nil for none).
type keaSubnet struct {
	ID          int
	Subnet      string
	Network     string
	UserContext map[string]any
}

// configuredSubnets are keaConfig's subnets, in the order Kea lists them:
// its own two, the first with a user context, then the two of its shared
// network, the first with a comment, which Kea keeps in the user context.
var configuredSubnets = []keaSubnet{
	{ID: 1, Subnet: "192.0.2.0/24", UserContext: map[string]any{
		"site": "lab", "vlan": float64(30), "owner": map[string]any{"team": "compat"},
		"rack-id": "r1", "rack.id": "r2",
	}},
	{ID: 2, Subnet: "198.18.0.0/20"},
	{ID: 3, Subnet: "203.0.113.0/26", Network: "compat-net",
		UserContext: map[string]any{"comment": "first in network"}},
	{ID: 4, Subnet: "203.0.113.64/26", Network: "compat-net"},
}

// detailedSubnets are the subnets read with subnet4-get, one of each kind:
// with a user context, without, and in the shared network.
var detailedSubnets = configuredSubnets[:3]

// configReply is a config-get reply's arguments, decoded for the hash beside
// the configuration and the subnets, those of the shared networks included.
type configReply struct {
	Hash  string `json:"hash"`
	Dhcp4 struct {
		Subnets        []configSubnet `json:"subnet4"`
		SharedNetworks []struct {
			Name    string         `json:"name"`
			Subnets []configSubnet `json:"subnet4"`
		} `json:"shared-networks"`
	} `json:"Dhcp4"`
}

// configSubnet is a subnet as config-get returns it.
type configSubnet struct {
	ID          int            `json:"id"`
	Subnet      string         `json:"subnet"`
	UserContext map[string]any `json:"user-context"`
}

// subnets returns the subnets reply holds: its own, then those of each
// shared network, in their order.
func (reply configReply) subnets() []keaSubnet {
	var subnets []keaSubnet
	add := func(network string, subnet configSubnet) {
		subnets = append(subnets, keaSubnet{ID: subnet.ID, Subnet: subnet.Subnet, Network: network, UserContext: subnet.UserContext})
	}
	for _, subnet := range reply.Dhcp4.Subnets {
		add("", subnet)
	}
	for _, network := range reply.Dhcp4.SharedNetworks {
		for _, subnet := range network.Subnets {
			add(network.Name, subnet)
		}
	}
	return subnets
}

// listedSubnet is a subnet as subnet4-list returns it.
type listedSubnet struct {
	ID            int     `json:"id"`
	Subnet        string  `json:"subnet"`
	SharedNetwork *string `json:"shared-network-name"`
}

// subnetDetail is the one subnet subnet4-get returns, decoded by key so a
// key the reply should not have is seen.
type subnetDetail map[string]any

// listedCommands is the commands list-commands says Kea, through client,
// supports.
func listedCommands(t *testing.T, client *kea.Client) []string {
	t.Helper()
	return decodeInto[[]string](t, "list-commands", callKea(t, client, "list-commands", nil))
}

// configHash is the hash config-hash-get returns through client.
func configHash(t *testing.T, client *kea.Client) string {
	t.Helper()
	return decodeInto[struct {
		Hash string `json:"hash"`
	}](t, "config-hash-get", callKea(t, client, "config-hash-get", nil)).Hash
}

// getSubnet returns the subnet with the ID id that subnet4-get returns
// through client, nil when the reply has no arguments, and the raw arguments.
func getSubnet(t *testing.T, client *kea.Client, id int) (subnetDetail, json.RawMessage) {
	t.Helper()
	arguments, err := callKeaErr(t, client, "subnet4-get", map[string]int{"id": id})
	if err != nil {
		t.Fatalf("subnet4-get of subnet %d: %v", id, err)
	}
	if len(arguments) == 0 {
		return nil, arguments
	}
	reply := decodeInto[struct {
		Subnets []subnetDetail `json:"subnet4"`
	}](t, "subnet4-get", arguments)
	if len(reply.Subnets) != 1 {
		t.Fatalf("subnet4-get of subnet %d returned %d subnets, want one", id, len(reply.Subnets))
	}
	return reply.Subnets[0], arguments
}

// assertConfigHoldsTheSubnets checks that config, a config-get reply, holds
// configuredSubnets, each with its prefix, shared network and user context,
// and carries hash, config-hash-get's hash of the same configuration.
func assertConfigHoldsTheSubnets(t *testing.T, config configReply, hash string) {
	t.Helper()
	if got := config.subnets(); !reflect.DeepEqual(got, configuredSubnets) {
		t.Errorf("config-get holds the subnets %+v, want %+v", got, configuredSubnets)
	}
	if hash == "" || config.Hash != hash {
		t.Errorf("config-get's hash is %q and config-hash-get's %q, want the same, not empty", config.Hash, hash)
	}
}

func TestARealKeaAnswersTheSubnetCommandsAsASubnetExportNeeds(t *testing.T) {
	// The subnet commands and configuration replies of the Kea under test,
	// with the subnet_cmds hook loaded, held to each property an export of
	// subnet identity would depend on. Each subtest is one property; its
	// name is what a failure reports.

	// Arrange
	settings, _ := runKea(t, keaConfigWith(t, subnetCommandsHook))
	client := kea.NewClient(settings, newRecordingTransport(t.ArtifactDir(), http.DefaultTransport))

	// Act: read everything, then add a subnet and read the hash again.
	commands := listedCommands(t, client)
	listed := decodeInto[struct {
		Subnets []listedSubnet `json:"subnets"`
	}](t, "subnet4-list", callKea(t, client, "subnet4-list", nil)).Subnets
	details := map[int]subnetDetail{}
	for _, subnet := range detailedSubnets {
		details[subnet.ID], _ = getSubnet(t, client, subnet.ID)
	}
	missing, missingArguments := getSubnet(t, client, subnetMissing)
	hashBefore := configHash(t, client)
	config := decodeInto[configReply](t, "config-get", callKea(t, client, "config-get", nil))
	callKea(t, client, "subnet4-add", map[string]any{
		"subnet4": []map[string]any{{"id": 5, "subnet": "203.0.113.128/26"}},
	})
	hashAfter := configHash(t, client)

	// Assert
	t.Run("list_commands_lists_the_subnet_and_configuration_commands", func(t *testing.T) {
		for _, want := range []string{"subnet4-list", "subnet4-get", "config-hash-get", "config-get"} {
			if !slices.Contains(commands, want) {
				t.Errorf("list-commands does not list %s", want)
			}
		}
	})
	t.Run("subnet4_list_names_every_subnet_with_its_prefix_and_shared_network", func(t *testing.T) {
		var got []keaSubnet
		for _, subnet := range listed {
			read := keaSubnet{ID: subnet.ID, Subnet: subnet.Subnet}
			if subnet.SharedNetwork != nil {
				read.Network = *subnet.SharedNetwork
			}
			got = append(got, read)
		}
		var want []keaSubnet
		for _, subnet := range configuredSubnets {
			want = append(want, keaSubnet{ID: subnet.ID, Subnet: subnet.Subnet, Network: subnet.Network})
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("subnet4-list gives %+v, want %+v", got, want)
		}
	})
	t.Run("subnet4_get_returns_the_subnet_with_its_own_user_context_and_no_network", func(t *testing.T) {
		// The subnet asked for, with its own context only: the one in the
		// shared network has neither the network's name nor its context.
		for _, subnet := range detailedSubnets {
			detail := details[subnet.ID]
			if id, _ := detail["id"].(float64); int(id) != subnet.ID || detail["subnet"] != subnet.Subnet {
				t.Errorf("subnet4-get of subnet %d returned subnet %v, %v; want %d, %s",
					subnet.ID, detail["id"], detail["subnet"], subnet.ID, subnet.Subnet)
				continue
			}
			context, hasContext := detail["user-context"].(map[string]any)
			if hasContext != (subnet.UserContext != nil) || !reflect.DeepEqual(context, subnet.UserContext) {
				t.Errorf("subnet %d's user-context is %v, want %v", subnet.ID, detail["user-context"], subnet.UserContext)
			}
			if name, ok := detail["shared-network-name"]; ok {
				t.Errorf("subnet %d has a shared-network-name, %v; want none", subnet.ID, name)
			}
		}
	})
	t.Run("subnet4_get_of_a_missing_subnet_answers_with_no_subnet", func(t *testing.T) {
		if missing != nil || len(missingArguments) != 0 {
			t.Errorf("subnet4-get of subnet %d returned %s, want an empty answer", subnetMissing, missingArguments)
		}
	})
	t.Run("config_get_holds_every_subnet_and_the_hash_config_hash_get_returns", func(t *testing.T) {
		assertConfigHoldsTheSubnets(t, config, hashBefore)
	})
	t.Run("the_hash_changes_when_a_subnet_is_added", func(t *testing.T) {
		if hashAfter == hashBefore {
			t.Errorf("config-hash-get returned %q before and after subnet4-add, want a new hash", hashBefore)
		}
	})
}

func TestARealKeaWithoutTheSubnetHookAnswersAsAFallbackNeeds(t *testing.T) {
	// The same Kea without the subnet_cmds hook: list-commands says so, a
	// subnet command is refused as unsupported, and config-get still gives
	// every subnet and the hash a reader of the configuration would use
	// instead.

	// Arrange
	settings, _ := runKea(t, keaConfig)
	client := kea.NewClient(settings, newRecordingTransport(t.ArtifactDir(), http.DefaultTransport))

	// Act
	commands := listedCommands(t, client)
	_, listErr := callKeaErr(t, client, "subnet4-list", nil)
	hash := configHash(t, client)
	config := decodeInto[configReply](t, "config-get", callKea(t, client, "config-get", nil))

	// Assert
	t.Run("list_commands_does_not_list_the_subnet_commands", func(t *testing.T) {
		if slices.Contains(commands, "subnet4-list") || slices.Contains(commands, "subnet4-get") {
			t.Errorf("list-commands lists a subnet command without the hook: %v", commands)
		}
		if !slices.Contains(commands, "config-get") {
			t.Errorf("list-commands does not list config-get, which Kea always has")
		}
	})
	t.Run("subnet4_list_is_refused_as_unsupported", func(t *testing.T) {
		if !errors.Is(listErr, errors.ErrUnsupported) {
			t.Errorf("subnet4-list without the hook: %v, want a failure matching errors.ErrUnsupported", listErr)
		}
	})
	t.Run("config_get_holds_every_subnet_and_the_hash_config_hash_get_returns", func(t *testing.T) {
		assertConfigHoldsTheSubnets(t, config, hash)
	})
}
