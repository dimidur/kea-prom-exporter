package keatest

// What a test reads of Kea's subnets and their pools from Kea's statistics:
// a statistic of each subnet, the statistics of each pool, and how many times
// over a subnet's pools count its capacity.
//
// One reason to change: what a test reads of a subnet or its pools.

import "testing"

// Pool is the pools of one pool-id in one subnet, which Kea counts under one
// key: subnet[SubnetID].pool[PoolID].<name>.
type Pool struct {
	SubnetID int
	PoolID   int
}

// SubnetValues returns, by subnet ID, the value newest, Kea's statistics by
// key, holds for the statistic called name of each subnet, its pools' left
// out.
func SubnetValues(newest map[string]float64, name string) map[int]float64 {
	values := map[int]float64{}
	for key, value := range newest {
		if subnetID, rest, isSubnet := readSubnetKey(key); isSubnet && rest == name {
			values[subnetID] = value
		}
	}
	return values
}

// PoolStatistics returns the values of newest, Kea's statistics by key, that
// are statistics of a subnet's pools: by Pool, then statistic name.
func PoolStatistics(newest map[string]float64) map[Pool]map[string]float64 {
	pools := map[Pool]map[string]float64{}
	for key, value := range newest {
		subnetID, rest, isSubnet := readSubnetKey(key)
		poolID, name, isPool := readPoolKey(rest)
		if !isSubnet || !isPool {
			continue
		}
		pool := Pool{SubnetID: subnetID, PoolID: poolID}
		if pools[pool] == nil {
			pools[pool] = map[string]float64{}
		}
		pools[pool][name] = value
	}
	return pools
}

// PoolValues returns, by pool-id, the value newest, Kea's statistics by key,
// holds for the statistic called name of each pool-id of the subnet with the
// given ID.
func PoolValues(newest map[string]float64, subnetID int, name string) map[int]float64 {
	values := map[int]float64{}
	for pool, statistics := range PoolStatistics(newest) {
		if value, ok := statistics[name]; ok && pool.SubnetID == subnetID {
			values[pool.PoolID] = value
		}
	}
	return values
}

// CapacityMultiples returns, by subnet ID, for each subnet whose pools have a
// total-addresses in newest, Kea's statistics by key, how many times over
// they count the subnet's own total-addresses: 1 when they add up to it. A
// subnet whose own total-addresses is missing or 0 cannot be compared with its
// pools, so it fails t.
func CapacityMultiples(t testing.TB, newest map[string]float64) map[int]float64 {
	t.Helper()
	capacities := map[int]float64{}
	for pool, statistics := range PoolStatistics(newest) {
		if capacity, ok := statistics[TotalAddresses]; ok {
			capacities[pool.SubnetID] += capacity
		}
	}
	multiples := map[int]float64{}
	for subnetID, pools := range capacities {
		total := newest[SubnetKey(subnetID, TotalAddresses)]
		if total == 0 {
			t.Fatalf("subnet %d's pools have %s, but the subnet has none or 0, so they cannot be compared with it", subnetID, TotalAddresses)
			continue
		}
		multiples[subnetID] = pools / total
	}
	return multiples
}
