package collect

// What the subnet_cmds hook's subnet4-list and subnet4-get answer about
// Kea's subnets.
//
// One reason to change: what subnet4-list or subnet4-get answer.

import (
	"encoding/json"
	"errors"
)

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

// readSubnetDetail returns the subnet the arguments of a subnet4-get reply
// hold, and true; it is false, with no error, when there are no arguments,
// as Kea answers for a subnet it does not have. The identity read carries
// no shared network, which subnet4-get leaves out.
func readSubnetDetail(arguments json.RawMessage) (subnetIdentity, bool, error) {
	if len(arguments) == 0 {
		return subnetIdentity{}, false, nil
	}
	var detail struct {
		Subnets []keaSubnet `json:"subnet4"`
	}
	if err := json.Unmarshal(arguments, &detail); err != nil {
		return subnetIdentity{}, false, err
	}
	if len(detail.Subnets) != 1 {
		return subnetIdentity{}, false, errNotOneSubnet
	}
	identities, err := subnetIdentities(detail.Subnets)
	if err != nil {
		return subnetIdentity{}, false, err
	}
	return identities[0], true, nil
}
