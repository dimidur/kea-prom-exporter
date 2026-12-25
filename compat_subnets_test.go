//go:build compat

package main

// The compatibility check of Kea's subnet commands and configuration
// replies, on a Kea with the subnet_cmds hook and on one without it, and of
// an exporter round on the one without it. Each property is a subtest; the
// replies are saved to the test's t.ArtifactDir(), formatted as fixtures,
// for captures to be taken from.

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/kea"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	dto "github.com/prometheus/client_model/go"
)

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

// contextLabelsFlag exports the site and comment keys of each subnet's
// user-context as labels.
const contextLabelsFlag = "--subnet-info-labels=site,comment"

// subnetInfoWithContext is the series of kea_dhcp4_subnet_info a round with
// contextLabelsFlag exports for configuredSubnets, ordered by the subnet
// label: each subnet's prefix, its shared network, and the site and comment
// of its own user-context, empty for a key the subnet lacks.
var subnetInfoWithContext = []map[string]string{
	{"subnet": "1", "prefix": "192.0.2.0/24", "shared_network": "", "context_site": "lab", "context_comment": ""},
	{"subnet": "2", "prefix": "198.18.0.0/20", "shared_network": "", "context_site": "", "context_comment": ""},
	{"subnet": "3", "prefix": "203.0.113.0/26", "shared_network": "compat-net", "context_site": "", "context_comment": "first in network"},
	{"subnet": "4", "prefix": "203.0.113.64/26", "shared_network": "compat-net", "context_site": "", "context_comment": ""},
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

// assertSubnetInfo checks that families hold the series of
// kea_dhcp4_subnet_info want lists, ordered by the subnet label's text, each
// with its labels and the value 1.
func assertSubnetInfo(t *testing.T, families []*dto.MetricFamily, want []map[string]string) {
	t.Helper()
	var got []map[string]string
	var notOne []float64
	for metric := range promtest.FamilyMetrics(families, "kea_dhcp4_subnet_info") {
		got = append(got, promtest.Labels(metric))
		if value := promtest.SampleValue(metric); value != 1 {
			notOne = append(notOne, value)
		}
	}
	slices.SortFunc(got, func(left, right map[string]string) int {
		return strings.Compare(left["subnet"], right["subnet"])
	})
	if !reflect.DeepEqual(got, want) || len(notOne) > 0 {
		t.Errorf("kea_dhcp4_subnet_info holds %v, values other than 1: %v; want %v, each 1", got, notOne, want)
	}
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
	// name is what a failure reports. One Kea serves every subtest, started
	// here since a container per property would multiply the run's time;
	// the subtests run in order, and the last, which adds a subnet, is the
	// only one that changes the configuration.

	// Arrange
	settings, _ := runKea(t, keaConfigWith(t, collect.SubnetCommandsHook))
	client := kea.NewClient(settings, newRecordingTransport(t.ArtifactDir(), http.DefaultTransport))

	// Act: each subtest sends its own commands to the Kea above.

	// Assert: each property in a subtest of its own.

	t.Run("list_commands_lists_the_subnet_and_configuration_commands", func(t *testing.T) {
		// A subnet export picks how it reads identity by what list-commands
		// lists; a subnet command missing there would send a Kea that has
		// the hook down the fallback path, which reads Kea's whole
		// configuration, secrets included, with a warning, where the
		// subnet commands read only its subnets. The export sends
		// config-hash-get before each read that uses user-context or
		// config-get, and falls back to config-get, which it takes every
		// Kea to offer, without asking list-commands for either; a Kea that
		// lacked one would fail the refreshes that send it.

		// Arrange: the parent's Kea, with the hook.

		// Act
		commands := listedCommands(t, client)

		// Assert
		for _, want := range []string{"subnet4-list", "subnet4-get", "config-hash-get", "config-get"} {
			if !slices.Contains(commands, want) {
				t.Errorf("list-commands does not list %s", want)
			}
		}
	})
	t.Run("subnet4_list_names_every_subnet_with_its_prefix_and_shared_network", func(t *testing.T) {
		// On a Kea with the hook the export takes each subnet's ID, prefix
		// and shared network from subnet4-list, since subnet4-get carries
		// no network; a subnet left out, or one without its network, would
		// be exported with a wrong identity.

		// Arrange: the parent's Kea, with the hook, and the subnets its
		// configuration has, without their user context, which
		// subnet4-list does not carry.
		var want []keaSubnet
		for _, subnet := range configuredSubnets {
			want = append(want, keaSubnet{ID: subnet.ID, Subnet: subnet.Subnet, Network: subnet.Network})
		}

		// Act
		listed := decodeInto[struct {
			Subnets []listedSubnet `json:"subnets"`
		}](t, "subnet4-list", callKea(t, client, "subnet4-list", nil)).Subnets

		// Assert
		var got []keaSubnet
		for _, subnet := range listed {
			read := keaSubnet{ID: subnet.ID, Subnet: subnet.Subnet}
			if subnet.SharedNetwork != nil {
				read.Network = *subnet.SharedNetwork
			}
			got = append(got, read)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("subnet4-list gives %+v, want %+v", got, want)
		}
	})
	t.Run("subnet4_get_returns_the_subnet_with_its_own_user_context_and_no_network", func(t *testing.T) {
		// subnet4-get is the only subnet command that carries a subnet's
		// user context. The subnet asked for, with its own context only:
		// the one in the shared network has neither the network's name nor
		// its context, so the export must take the network from
		// subnet4-list.

		// Arrange: the parent's Kea, with the hook.

		// Act
		details := map[int]subnetDetail{}
		for _, subnet := range detailedSubnets {
			details[subnet.ID], _ = getSubnet(t, client, subnet.ID)
		}

		// Assert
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
		// A subnet removed between subnet4-list and its subnet4-get is
		// answered so; read as a failure, it would take a serving Kea's
		// subnet export down on every configuration change.

		// Arrange: the parent's Kea, with the hook, which has no subnet
		// subnetMissing.

		// Act
		missing, missingArguments := getSubnet(t, client, subnetMissing)

		// Assert
		if missing != nil || len(missingArguments) != 0 {
			t.Errorf("subnet4-get of subnet %d returned %s, want an empty answer", subnetMissing, missingArguments)
		}
	})
	t.Run("config_get_holds_every_subnet_and_the_hash_config_hash_get_returns", func(t *testing.T) {
		// config-get is the read of identity a Kea without the hook falls
		// back on, and the hash it caches beside the identity must be
		// config-hash-get's, or the cache would never be found unchanged
		// and the whole configuration would be read every round.

		// Arrange: the parent's Kea, with the hook, and the hash of its
		// configuration as config-hash-get gives it.
		hash := configHash(t, client)

		// Act
		config := decodeInto[configReply](t, "config-get", callKea(t, client, "config-get", nil))

		// Assert
		assertConfigHoldsTheSubnets(t, config, hash)
	})
	t.Run("the_hash_changes_when_a_subnet_is_added", func(t *testing.T) {
		// The export reads identity again only when the hash changes, so a
		// change of subnets that left the hash as it was would keep the old
		// identity exported until the exporter restarts.

		// Arrange: the parent's Kea, with the hook, and the hash of its
		// configuration before the change.
		hashBefore := configHash(t, client)

		// Act
		callKea(t, client, "subnet4-add", map[string]any{
			"subnet4": []map[string]any{{"id": 5, "subnet": "203.0.113.128/26"}},
		})
		hashAfter := configHash(t, client)

		// Assert
		if hashAfter == hashBefore {
			t.Errorf("config-hash-get returned %q before and after subnet4-add, want a new hash", hashBefore)
		}
	})
}

func TestARealKeaWithoutTheSubnetHookAnswersAsAFallbackNeeds(t *testing.T) {
	// The same Kea without the subnet_cmds hook: list-commands says so, a
	// subnet command is refused as unsupported, and config-get still gives
	// every subnet and the hash a reader of the configuration would use
	// instead, as the exporter's subnet export does. One Kea serves every
	// subtest, started here since a container per property would multiply
	// the run's time; no subtest changes its configuration.

	// Arrange
	settings, _ := runKea(t, keaConfig)
	client := kea.NewClient(settings, newRecordingTransport(t.ArtifactDir(), http.DefaultTransport))

	// Act: each subtest sends its own commands to the Kea above, or runs
	// an exporter round against it.

	// Assert: each property in a subtest of its own.

	t.Run("list_commands_does_not_list_the_subnet_commands", func(t *testing.T) {
		// Without the hook the export must read identity from config-get;
		// a list that named a subnet command Kea cannot answer would keep
		// the export on a path that fails every refresh.

		// Arrange: the parent's Kea, without the hook.

		// Act
		commands := listedCommands(t, client)

		// Assert
		if slices.Contains(commands, "subnet4-list") || slices.Contains(commands, "subnet4-get") {
			t.Errorf("list-commands lists a subnet command without the hook: %v", commands)
		}
		if !slices.Contains(commands, "config-get") {
			t.Errorf("list-commands does not list config-get, which Kea always has")
		}
	})
	t.Run("subnet4_list_is_refused_as_unsupported", func(t *testing.T) {
		// Without the hook Kea must refuse a subnet command with its
		// unsupported result, which the client reports as
		// errors.ErrUnsupported: that answer tells a missing hook from a
		// failing Kea, and shows this Kea is one the export must read from
		// config-get, not one failing for another reason.

		// Arrange: the parent's Kea, without the hook.

		// Act
		_, listErr := callKeaErr(t, client, "subnet4-list", nil)

		// Assert
		if !errors.Is(listErr, errors.ErrUnsupported) {
			t.Errorf("subnet4-list without the hook: %v, want a failure matching errors.ErrUnsupported", listErr)
		}
	})
	t.Run("config_get_holds_every_subnet_and_the_hash_config_hash_get_returns", func(t *testing.T) {
		// Without the hook config-get is the only read of identity, and the
		// hash it caches beside the identity must be config-hash-get's, or
		// the cache would never be found unchanged and the whole
		// configuration would be read every round.

		// Arrange: the parent's Kea, without the hook, and the hash of its
		// configuration as config-hash-get gives it.
		hash := configHash(t, client)

		// Act
		config := decodeInto[configReply](t, "config-get", callKea(t, client, "config-get", nil))

		// Assert
		assertConfigHoldsTheSubnets(t, config, hash)
	})
	t.Run("a_round_with_subnet_info", func(t *testing.T) {
		// An exporter with --subnet-info against a Kea without the hook
		// reads subnet identity from config-get. Each subtest is one
		// property of that one round; its name is what a failure reports.

		// Arrange: the parent's Kea, without the hook, and an exporter with
		// the subnet export on and the same user-context labels as the main
		// compatibility test's round, which reads them with the subnet
		// commands.
		runner, records, _ := newCompatRound(t, settings,
			newRecordingTransport(t.ArtifactDir(), http.DefaultTransport), "--subnet-info", contextLabelsFlag)

		// Act
		families := gatherRound(t, runner, settings)

		// Assert: each property in a subtest of its own, which reads it from
		// the round above.

		t.Run("every_control_command_succeeds", func(t *testing.T) {
			// A command this Kea refused or answered in a shape the exporter
			// cannot read would set kea_up to 0, and every site without the
			// hook would see its Kea as down.

			// Arrange: the families are the parent's round.

			// Act
			up := promtest.SumOf(families, "kea_up")

			// Assert
			if up != 1 {
				t.Errorf("kea_up = %v, want 1: a control command failed against this Kea", up)
			}
		})
		t.Run("subnet_info_is_every_subnet_with_its_identity_and_context", func(t *testing.T) {
			// config-get must give every subnet the labels the subnet
			// commands give it, the shared network from where Kea nests the
			// subnet and each label's value from the subnet's own
			// user-context; labels that differed by how Kea was set up would
			// break dashboards joined on them when a site loads or drops the
			// hook.

			// Arrange
			want := subnetInfoWithContext

			// Act: the families are the parent's round.

			// Assert
			assertSubnetInfo(t, families, want)
		})
		t.Run("a_round_warns_it_reads_the_whole_configuration", func(t *testing.T) {
			// config-get carries Kea's secrets, so the exporter must say it
			// reads it and how to avoid that; a silent fallback would read
			// a site's secrets unannounced.

			// Arrange: the records are the parent's round's.

			// Act
			warned := records.Has(slog.LevelWarn,
				"reading subnet identity from Kea's whole configuration, secrets included; "+
					"load libdhcp_subnet_cmds.so in Kea to read only the subnets",
				slog.String("source", "config-get"))

			// Assert
			if !warned {
				var warnings []logtest.Record
				for _, record := range records.All() {
					if record.Level >= slog.LevelWarn {
						warnings = append(warnings, record)
					}
				}
				t.Errorf("no warning that subnet identity is read from config-get; warnings logged: %+v", warnings)
			}
		})
	})
}
