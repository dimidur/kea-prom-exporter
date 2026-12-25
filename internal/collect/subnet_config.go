package collect

// What Kea's configuration says about its subnets, and the hash that tells
// one configuration from another, as config-get and config-hash-get return
// them.
//
// One reason to change: what config-get or config-hash-get answer.

import (
	"encoding/json"
	"errors"
)

// Kea's control commands that return its configuration, or tell one
// configuration from another.
const (
	// cmdConfigGet returns Kea's whole configuration, secrets included, and
	// its hash.
	cmdConfigGet = "config-get"
	// cmdConfigHashGet returns the hash of Kea's configuration.
	cmdConfigHashGet = "config-hash-get"
)

// errNoConfigHash is why a reply about Kea's configuration cannot be read:
// it holds no hash of the configuration.
var errNoConfigHash = errors.New("the reply holds no configuration hash")

// configSubnets is what a config-get reply says about Kea's subnets: the
// identity of each, and the hash of the configuration they were read from.
type configSubnets struct {
	hash    string
	subnets []subnetIdentity
}

// keaConfig is the part of config-get's arguments that identifies the
// subnets. Nothing else of the configuration, which holds secrets, is
// decoded.
type keaConfig struct {
	Hash  string `json:"hash"`
	Dhcp4 struct {
		Subnets        []keaSubnet `json:"subnet4"`
		SharedNetworks []struct {
			Name    string      `json:"name"`
			Subnets []keaSubnet `json:"subnet4"`
		} `json:"shared-networks"`
	} `json:"Dhcp4"`
}

// decodeConfigSubnets returns the subnets the arguments of a config-get
// reply configure, those outside a shared network first, then each shared
// network's, each subnet in the network it is configured in, with the hash
// of that configuration.
func decodeConfigSubnets(arguments json.RawMessage) (configSubnets, error) {
	var config keaConfig
	if err := json.Unmarshal(arguments, &config); err != nil {
		return configSubnets{}, err
	}
	if config.Hash == "" {
		return configSubnets{}, errNoConfigHash
	}
	subnets := config.Dhcp4.Subnets
	for _, network := range config.Dhcp4.SharedNetworks {
		for _, subnet := range network.Subnets {
			subnet.SharedNetworkName = network.Name
			subnets = append(subnets, subnet)
		}
	}
	identities, err := subnetIdentities(subnets)
	if err != nil {
		return configSubnets{}, err
	}
	return configSubnets{hash: config.Hash, subnets: identities}, nil
}

// decodeConfigHash returns the hash the arguments of a config-hash-get
// reply hold.
func decodeConfigHash(arguments json.RawMessage) (string, error) {
	var hash struct {
		Hash string `json:"hash"`
	}
	if err := json.Unmarshal(arguments, &hash); err != nil {
		return "", err
	}
	if hash.Hash == "" {
		return "", errNoConfigHash
	}
	return hash.Hash, nil
}
