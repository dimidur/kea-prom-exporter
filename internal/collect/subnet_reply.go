package collect

// What the subnet_cmds hook's subnet4-list and subnet4-get answer about
// Kea's subnets.
//
// One reason to change: what subnet4-list or subnet4-get answer.

import (
	"encoding/json"
	"errors"
)

// SubnetCommandsHook is the Kea hook library that provides subnet4-list and
// subnet4-get.
const SubnetCommandsHook = "libdhcp_subnet_cmds.so"

// Kea's control commands of the subnet_cmds hook that read its IPv4
// subnets.
const (
	// cmdSubnet4List lists every IPv4 subnet: its ID, its prefix and the
	// shared network it is in.
	cmdSubnet4List = "subnet4-list"
	// cmdSubnet4Get returns one IPv4 subnet, its user-context included.
	cmdSubnet4Get = "subnet4-get"
)

// errNotOneSubnet is why a subnet4-get reply cannot be read: it does not
// hold exactly one subnet.
var errNotOneSubnet = errors.New("the reply does not hold exactly one subnet")

// decodeSubnetList returns the subnets the arguments of a subnet4-list
// reply list, in the order listed, without their user-context, which
// subnet4-list leaves out.
func decodeSubnetList(arguments json.RawMessage) ([]subnetIdentity, error) {
	var list struct {
		Subnets []keaSubnet `json:"subnets"`
	}
	if err := json.Unmarshal(arguments, &list); err != nil {
		return nil, err
	}
	return subnetIdentities(list.Subnets)
}

// subnetDetail is what subnet4-get says of one subnet: its identity,
// without the shared network, which subnet4-get leaves out, and whether Kea
// has the subnet at all.
type subnetDetail struct {
	subnet subnetIdentity
	found  bool
}

// readSubnetDetail returns what the arguments of a subnet4-get reply say of
// the subnet: found, with its identity, or not found, with no error, when
// there are no arguments, as Kea answers for a subnet it does not have.
func readSubnetDetail(arguments json.RawMessage) (subnetDetail, error) {
	if len(arguments) == 0 {
		return subnetDetail{}, nil
	}
	var detail struct {
		Subnets []keaSubnet `json:"subnet4"`
	}
	if err := json.Unmarshal(arguments, &detail); err != nil {
		return subnetDetail{}, err
	}
	if len(detail.Subnets) != 1 {
		return subnetDetail{}, errNotOneSubnet
	}
	identities, err := subnetIdentities(detail.Subnets)
	if err != nil {
		return subnetDetail{}, err
	}
	return subnetDetail{subnet: identities[0], found: true}, nil
}
