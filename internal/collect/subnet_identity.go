package collect

// What identifies one of Kea's subnets, as any of Kea's replies writes a
// subnet.
//
// One reason to change: what identifies a subnet, or how Kea writes it.

import (
	"encoding/json"
	"errors"
	"net/netip"
)

// errSubnetWithoutIdentity is why a reply about Kea's subnets cannot be
// read: a subnet in it has no ID or no prefix.
var errSubnetWithoutIdentity = errors.New("a subnet has no ID or no prefix")

// subnetIdentity is what identifies one of Kea's subnets: its ID, its
// prefix, the shared network it is in, empty outside one, and its
// user-context, each key's value as Kea wrote it, nil when it has none.
type subnetIdentity struct {
	id      uint32
	prefix  netip.Prefix
	network string
	context map[string]json.RawMessage
}

// keaSubnet is a subnet as Kea writes one, with only the fields that
// identify it. SharedNetworkName is empty where Kea writes it as null or
// leaves it out.
type keaSubnet struct {
	ID                uint32                     `json:"id"`
	Subnet            netip.Prefix               `json:"subnet"`
	SharedNetworkName string                     `json:"shared-network-name"`
	UserContext       map[string]json.RawMessage `json:"user-context"`
}

// subnetIdentities returns the identity of each of subnets, in order, or
// errSubnetWithoutIdentity when one lacks its ID or its prefix.
func subnetIdentities(subnets []keaSubnet) ([]subnetIdentity, error) {
	identities := make([]subnetIdentity, 0, len(subnets))
	for _, subnet := range subnets {
		if subnet.ID == 0 || !subnet.Subnet.IsValid() {
			return nil, errSubnetWithoutIdentity
		}
		identities = append(identities, subnetIdentity{
			id:      subnet.ID,
			prefix:  subnet.Subnet,
			network: subnet.SharedNetworkName,
			context: subnet.UserContext,
		})
	}
	return identities, nil
}
