package keatest

// Kea's names for the statistics of its subnets and their pools, written and
// read back.
//
// One reason to change: how Kea names a subnet's or a pool's statistic.

import "fmt"

// Kea's names for statistics it keeps for each subnet, server-wide and for
// the pools of each pool-id of a subnet: the addresses its pools hold, those
// assigned, those declined, and the counters of addresses assigned, leases
// reclaimed and declined addresses reclaimed.
const (
	TotalAddresses     = "total-addresses"
	AssignedAddresses  = "assigned-addresses"
	DeclinedAddresses  = "declined-addresses"
	CumulativeAssigned = "cumulative-assigned-addresses"
	ReclaimedLeases    = "reclaimed-leases"
	ReclaimedDeclined  = "reclaimed-declined-addresses"
)

// Kea's names for the allocation failures it counts for each subnet and
// server-wide: by scope, as a subnet outside any shared network or as a
// shared network; by cause, as attempts exhausted or as no pools; and by
// client class.
const (
	FailedInSubnet        = "v4-allocation-fail-subnet"
	FailedInSharedNetwork = "v4-allocation-fail-shared-network"
	FailedAfterAttempts   = "v4-allocation-fail"
	FailedWithNoPools     = "v4-allocation-fail-no-pools"
	FailedByClass         = "v4-allocation-fail-classes"
)

// AllocationFailures returns every name Kea counts a failed allocation under.
func AllocationFailures() []string {
	return []string{FailedInSubnet, FailedInSharedNetwork, FailedAfterAttempts, FailedWithNoPools, FailedByClass}
}

// subnetKeyFormat is how Kea names a statistic of a subnet, subnet[N].<name>,
// and poolKeyFormat how it names, inside that, a statistic of the pools of
// one pool-id, pool[P].<name>. Both write keys and read them back.
const (
	subnetKeyFormat = "subnet[%d].%s"
	poolKeyFormat   = "pool[%d].%s"
)

// SubnetKey is Kea's name for the statistic called name of the subnet with
// the given ID.
func SubnetKey(id int, name string) string {
	return fmt.Sprintf(subnetKeyFormat, id, name)
}

// PoolKey is Kea's name for the statistic called name of the pools with the
// given pool-id in the subnet with the given ID.
func PoolKey(subnetID, poolID int, name string) string {
	return SubnetKey(subnetID, fmt.Sprintf(poolKeyFormat, poolID, name))
}

// readSubnetKey returns the subnet ID and the rest of key, a statistic of a
// subnet as SubnetKey writes it, and whether key is one.
func readSubnetKey(key string) (int, string, bool) {
	var id int
	var rest string
	read, err := fmt.Sscanf(key, subnetKeyFormat, &id, &rest)
	return id, rest, read == 2 && err == nil
}

// readPoolKey returns the pool-id and the statistic name of rest, the part of
// a subnet's statistic key after subnet[N]. as PoolKey writes it, and whether
// rest is one.
func readPoolKey(rest string) (int, string, bool) {
	var poolID int
	var name string
	read, err := fmt.Sscanf(rest, poolKeyFormat, &poolID, &name)
	return poolID, name, read == 2 && err == nil
}
