//go:build compat

package main

// The configurations the compatibility checks start Kea with, as the tests
// write and read them: keaConfig, the edits a check makes to it, and the
// subnets, pools and shared networks a configuration or a subnet command
// holds.

import (
	_ "embed"
	"encoding/json"
	"testing"
)

// keaConfig is the configuration the compatibility checks start Kea with,
// unless a check edits it: two subnets of their own, one with a user context,
// a shared network of two more, the lease_cmds hook, and a control socket on
// 8001 that takes basic auth from files in /kea/config.
//
//go:embed testdata/kea-dhcp4.json
var keaConfig []byte

// subnetDefinition is a subnet as Kea's configuration and its subnet
// commands write it: its ID, its prefix, its pools and its user context, nil
// for none.
type subnetDefinition struct {
	ID          int              `json:"id"`
	Subnet      string           `json:"subnet"`
	Pools       []poolDefinition `json:"pools,omitempty"`
	UserContext map[string]any   `json:"user-context,omitempty"`
}

// poolDefinition is a pool as Kea's configuration writes it: its range, and
// its pool-id, 0 for none.
type poolDefinition struct {
	Pool   string `json:"pool"`
	PoolID int    `json:"pool-id,omitempty"`
}

// networkDefinition is a shared network as Kea's configuration writes it: its
// name and its subnets.
type networkDefinition struct {
	Name    string             `json:"name"`
	Subnets []subnetDefinition `json:"subnet4"`
}

// dhcp4Config is a configuration's Dhcp4, read for its subnets: its own and
// those of its shared networks.
type dhcp4Config struct {
	Subnets        []subnetDefinition  `json:"subnet4"`
	SharedNetworks []networkDefinition `json:"shared-networks"`
}

// networkedSubnet is a subnet of a configuration and the shared network it is
// in, "" for none.
type networkedSubnet struct {
	subnetDefinition
	network string
}

// subnets returns the subnets of config: its own, then those of each shared
// network, in their order.
func (config dhcp4Config) subnets() []networkedSubnet {
	var subnets []networkedSubnet
	for _, own := range config.Subnets {
		subnets = append(subnets, networkedSubnet{subnetDefinition: own})
	}
	for _, network := range config.SharedNetworks {
		for _, member := range network.Subnets {
			subnets = append(subnets, networkedSubnet{subnetDefinition: member, network: network.Name})
		}
	}
	return subnets
}

// configuredDhcp4 returns the Dhcp4 of configuration, a configuration of the
// Kea under test; one that does not decode fails t.
func configuredDhcp4(t *testing.T, configuration []byte) dhcp4Config {
	t.Helper()
	var decoded struct {
		Dhcp4 dhcp4Config `json:"Dhcp4"`
	}
	if err := json.Unmarshal(configuration, &decoded); err != nil {
		t.Fatalf("decode the Dhcp4 of a configuration of the Kea under test: %v", err)
	}
	return decoded.Dhcp4
}

// editedConfig returns base, a configuration of the Kea under test, with edit
// applied to its Dhcp4, every other part kept as it is.
func editedConfig(t *testing.T, base []byte, edit func(dhcp4 map[string]any)) []byte {
	t.Helper()
	var config map[string]json.RawMessage
	if err := json.Unmarshal(base, &config); err != nil {
		t.Fatalf("decode the base configuration: %v", err)
	}
	var dhcp4 map[string]any
	if err := json.Unmarshal(config["Dhcp4"], &dhcp4); err != nil {
		t.Fatalf("decode the base configuration's Dhcp4: %v", err)
	}
	edit(dhcp4)
	var err error
	if config["Dhcp4"], err = json.Marshal(dhcp4); err != nil {
		t.Fatalf("encode the edited Dhcp4: %v", err)
	}
	edited, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("encode the edited configuration: %v", err)
	}
	return edited
}

// keaConfigWith returns base, a configuration of the Kea under test, with the
// hook library called library added to its hooks-libraries, every other part
// kept as it is.
func keaConfigWith(t *testing.T, base []byte, library string) []byte {
	t.Helper()
	return editedConfig(t, base, func(dhcp4 map[string]any) {
		hooks, _ := dhcp4["hooks-libraries"].([]any)
		dhcp4["hooks-libraries"] = append(hooks, map[string]any{"library": library})
	})
}
