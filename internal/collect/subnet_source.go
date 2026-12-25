package collect

// Which way Kea's subnet identity is read, by the commands Kea offers.
//
// One reason to change: which commands a way of reading subnet identity
// needs Kea to offer.

import "slices"

// cmdListCommands is Kea's control command that lists the commands it
// offers, those of its loaded hooks included.
const cmdListCommands = "list-commands"

// subnetSource is a way of reading Kea's subnet identity. The zero value is
// none.
type subnetSource int

const (
	// subnetSourceList reads subnet4-list, which has no user-context, every
	// time.
	subnetSourceList subnetSource = iota + 1
	// subnetSourceListAndDetail asks config-hash-get first and, when the
	// hash changed, reads subnet4-list, then subnet4-get for each subnet,
	// which has its user-context.
	subnetSourceListAndDetail
	// subnetSourceConfig asks config-hash-get first and, when the hash
	// changed, reads the subnets out of config-get, Kea's whole
	// configuration.
	subnetSourceConfig
)

// chooseSubnetSource returns the way of reading subnet identity that the
// commands listed, as list-commands lists them, offer: subnet4-list when it
// is listed and no user-context is wanted, subnet4-list and subnet4-get
// when both are listed and user-context is wanted, and config-get, which
// every Kea offers, otherwise.
func chooseSubnetSource(listed []string, wantContext bool) subnetSource {
	switch {
	case !slices.Contains(listed, cmdSubnet4List):
		return subnetSourceConfig
	case !wantContext:
		return subnetSourceList
	case slices.Contains(listed, cmdSubnet4Get):
		return subnetSourceListAndDetail
	default:
		return subnetSourceConfig
	}
}

// possibleSubnetSources returns every way chooseSubnetSource may return for
// wantContext, whatever commands are listed: subnet4-list alone without
// user-context, subnet4-list and subnet4-get with it, and config-get
// either way.
func possibleSubnetSources(wantContext bool) []subnetSource {
	if wantContext {
		return []subnetSource{subnetSourceListAndDetail, subnetSourceConfig}
	}
	return []subnetSource{subnetSourceList, subnetSourceConfig}
}

// String names the commands the source reads subnet identity with, or says
// it is none.
func (s subnetSource) String() string {
	switch s {
	case subnetSourceList:
		return cmdSubnet4List
	case subnetSourceListAndDetail:
		return cmdSubnet4List + " and " + cmdSubnet4Get
	case subnetSourceConfig:
		return cmdConfigGet
	default:
		return "none"
	}
}
