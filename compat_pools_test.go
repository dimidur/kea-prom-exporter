//go:build compat

package main

// The compatibility check of Kea's per-pool statistics: which key Kea counts
// a pool under, how a subnet's pool capacities relate to its own, which pool
// a lease counts against, and what adding, updating and deleting a subnet,
// adding a shared network, and a full reconfiguration do to them, on a Kea
// of its own whose subnets have pools with and without a pool-id. Each property is a subtest; the replies are
// saved to the test's t.ArtifactDir(), formatted as fixtures, for captures to
// be taken from.

import (
	"maps"
	"net/http"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/kea"
)

// The pool-ids of the per-pool check's pools: noPoolID, under which Kea
// counts every pool without one, and the two of the subnet whose pools each
// have one, numbered apart from the pools' positions and out of their order,
// so the key cannot be read as a position.
const (
	noPoolID     = 0
	firstPoolID  = 9
	secondPoolID = 7
)

// The subnets of poolsSubnets: the one whose pools have no pool-id, and the
// one whose pools each have their own.
const (
	unnumberedPoolsSubnetID = 1
	numberedPoolsSubnetID   = 2
)

// poolsSubnets are the subnets the per-pool check's Kea starts with, from RFC
// 5737's documentation ranges: one whose two pools have no pool-id, and one
// whose two pools have firstPoolID and secondPoolID.
var poolsSubnets = []subnetDefinition{
	{ID: unnumberedPoolsSubnetID, Subnet: "192.0.2.0/24", Pools: []poolDefinition{
		{Pool: "192.0.2.10 - 192.0.2.19"},
		{Pool: "192.0.2.30 - 192.0.2.34"},
	}},
	{ID: numberedPoolsSubnetID, Subnet: "198.51.100.0/24", Pools: []poolDefinition{
		{Pool: "198.51.100.10 - 198.51.100.19", PoolID: firstPoolID},
		{Pool: "198.51.100.30 - 198.51.100.34", PoolID: secondPoolID},
	}},
}

// The subnets the test adds, each with one pool without a pool-id, from RFC
// 5737's 203.0.113.0/24, which poolsSubnets do not overlap: addedSubnet with
// subnet4-add, then given again with subnet4-update; networkSubnet in
// addedNetwork with network4-add; deletedSubnet with subnet4-add, then
// removed with subnet4-del; keptSubnet with subnet4-add, before the
// configuration is set again.
var (
	addedSubnet = subnetDefinition{
		ID: 3, Subnet: "203.0.113.0/26", Pools: []poolDefinition{{Pool: "203.0.113.10 - 203.0.113.19"}},
	}
	networkSubnet = subnetDefinition{
		ID: 4, Subnet: "203.0.113.64/26", Pools: []poolDefinition{{Pool: "203.0.113.74 - 203.0.113.83"}},
	}
	deletedSubnet = subnetDefinition{
		ID: 5, Subnet: "203.0.113.128/26", Pools: []poolDefinition{{Pool: "203.0.113.138 - 203.0.113.147"}},
	}
	keptSubnet = subnetDefinition{
		ID: 6, Subnet: "203.0.113.192/26", Pools: []poolDefinition{{Pool: "203.0.113.202 - 203.0.113.211"}},
	}
)

// addedNetwork is the shared network network4-add adds networkSubnet in.
const addedNetwork = "compat-pools-net"

// poolLeases are the leases the test adds to poolsSubnets. In the subnet
// whose pools have no pool-id: one in each pool and one outside both. In the
// one whose pools have one each: one in each pool with its pool-id, as Kea
// stores a lease it hands out from that pool; one in the first pool without
// a pool-id, as Kea stores a lease from before the pool had one; one in the
// second pool with the first pool's pool-id; and one outside both pools.
var poolLeases = []seededLease{
	{Address: "192.0.2.10", MAC: "02:00:00:05:00:01"},
	{Address: "192.0.2.30", MAC: "02:00:00:05:00:02"},
	{Address: "192.0.2.100", MAC: "02:00:00:05:00:03"},
	{Address: "198.51.100.10", MAC: "02:00:00:05:00:04", PoolID: firstPoolID},
	{Address: "198.51.100.30", MAC: "02:00:00:05:00:05", PoolID: secondPoolID},
	{Address: "198.51.100.11", MAC: "02:00:00:05:00:06"},
	{Address: "198.51.100.31", MAC: "02:00:00:05:00:07", PoolID: firstPoolID},
	{Address: "198.51.100.100", MAC: "02:00:00:05:00:08"},
}

// recountedNumberedPools is what a recount of the leases leaves the pools of
// the subnet whose pools each have a pool-id with assigned, by pool-id: the
// leases that hold it, 198.51.100.10 and 198.51.100.31 under the first and
// 198.51.100.30 under the second.
var recountedNumberedPools = map[int]float64{firstPoolID: 2, secondPoolID: 1}

// leasesUnderNoPoolID is how many leases of the subnet whose pools each have
// a pool-id hold pool-id 0, which none of its pools has: 198.51.100.11 and
// 198.51.100.100.
const leasesUnderNoPoolID = 2

// poolCounters are the per-pool statistics Kea counts up from 0, as it does
// the subnet's statistics of the same names.
var poolCounters = []string{cumulativeAssigned, reclaimedLeases, reclaimedDeclined}

// poolsKeaConfig returns keaConfig with the subnet_cmds hook, poolsSubnets in
// place of its subnets and shared networks, and its leases persisted, for the
// reason docs/explanation/project.md, "Compatibility is checked against a
// real Kea", gives.
func poolsKeaConfig(t *testing.T) []byte {
	t.Helper()
	return editedConfig(t, keaConfigWith(t, keaConfig, collect.SubnetCommandsHook), func(dhcp4 map[string]any) {
		dhcp4["subnet4"] = poolsSubnets
		delete(dhcp4, "shared-networks")
		dhcp4["lease-database"] = map[string]any{"type": "memfile", "persist": true}
	})
}

// poolValues returns, by pool-id, the value stats holds for key of each pool
// of the subnet with the given ID.
func poolValues(stats map[string]sample, subnetID int, key string) map[int]float64 {
	values := map[int]float64{}
	for name, value := range stats {
		id, subnetStatistic, isSubnet := readSubnetKey(name)
		poolID, poolStatistic, isPool := readPoolKey(subnetStatistic)
		if isSubnet && id == subnetID && isPool && poolStatistic == key {
			values[poolID] = value.value
		}
	}
	return values
}

// capacityMultiples returns, by subnet ID, for each subnet stats holds a
// total-addresses for, how many times over its pools' total-addresses count
// it: 1 when they add up to the subnet's own. A subnet whose total-addresses
// is 0 cannot be compared with its pools, so it fails t and is left out.
func capacityMultiples(t *testing.T, stats map[string]sample) map[int]float64 {
	t.Helper()
	multiples := map[int]float64{}
	for name, total := range stats {
		id, key, isSubnet := readSubnetKey(name)
		if !isSubnet || key != totalAddresses {
			continue
		}
		if total.value == 0 {
			t.Errorf("subnet %d has %s 0, so its pools' capacity cannot be compared with it", id, totalAddresses)
			continue
		}
		var pools float64
		for _, capacity := range poolValues(stats, id, totalAddresses) {
			pools += capacity
		}
		multiples[id] = pools / total.value
	}
	return multiples
}

// assertCapacityMultiples checks that the pools of each subnet in stats count
// the subnet's own capacity as many times over as want says, by subnet ID.
func assertCapacityMultiples(t *testing.T, stats map[string]sample, want map[int]float64) {
	t.Helper()
	if got := capacityMultiples(t, stats); !maps.Equal(got, want) {
		t.Errorf("the subnets' pool capacities count their own %v times over, by subnet ID; want %v", got, want)
	}
}

// assertAssigned checks that the pools of each subnet in wantPools have the
// assigned addresses it lists by pool-id, and each subnet in wantSubnets the
// assigned addresses it lists.
func assertAssigned(t *testing.T, stats map[string]sample, wantPools map[int]map[int]float64, wantSubnets map[int]float64) {
	t.Helper()
	for id, want := range wantPools {
		if got := poolValues(stats, id, assignedAddresses); !maps.Equal(got, want) {
			t.Errorf("subnet %d's pools have %v assigned by pool-id, want %v", id, got, want)
		}
	}
	for id, want := range wantSubnets {
		if got := stats[subnetKey(id, assignedAddresses)].value; got != want {
			t.Errorf("subnet %d has %v assigned, want %v", id, got, want)
		}
	}
}

// assertConfiguredPools checks that the pools of the subnet with the given ID
// have the assigned addresses want lists for each pool-id in it, whatever
// stats holds for other pool-ids.
func assertConfiguredPools(t *testing.T, stats map[string]sample, subnetID int, want map[int]float64) {
	t.Helper()
	assigned := poolValues(stats, subnetID, assignedAddresses)
	got := map[int]float64{}
	for poolID := range want {
		got[poolID] = assigned[poolID]
	}
	if !maps.Equal(got, want) {
		t.Errorf("subnet %d's configured pools have %v assigned by pool-id, want %v", subnetID, got, want)
	}
}

// requireCountedAgain fails t, as a property not exercised, unless Kea, read
// through client, counts the pools of the subnet with the given ID more than
// once.
func requireCountedAgain(t *testing.T, client *kea.Client, subnetID int) {
	t.Helper()
	if multiples := capacityMultiples(t, statistics(t, client)); multiples[subnetID] <= 1 {
		t.Fatalf("Kea does not count subnet %d's pools again (%v), so this property was not exercised", subnetID, multiples)
	}
}

func TestARealKeaCountsPerPoolStatisticsAsAPerPoolExportNeeds(t *testing.T) {
	// Kea's per-pool statistics, held to each property an export of them
	// would depend on: what the key's pool-id stands for, that a subnet's
	// pool capacities add up to its own while Kea counts them right, which
	// commands count them wrong and which put them right, and which pool
	// Kea counts a lease against. Each subtest is one property; its name is
	// what a failure reports. One Kea serves every subtest, started here
	// since a container per property would multiply the run's time, and
	// apart from the other tests' Kea, whose subnets this one's commands
	// would change. The subtests run in order, each on the state the ones
	// before it left.

	// Arrange
	settings, _ := runKea(t, poolsKeaConfig(t))
	client := kea.NewClient(settings, newRecordingTransport(t.ArtifactDir(), http.DefaultTransport))

	// Act: each subtest adds leases, sends subnet commands or sets the
	// configuration again.

	// Assert: each property in a subtest of its own.

	t.Run("a_pools_statistics_are_keyed_by_its_pool_id", func(t *testing.T) {
		// Kea counts a pool under its pool-id, every pool without one under
		// 0, with the capacities of the pools sharing a key added together;
		// so the key names a group of pools, not a pool.

		// Arrange: the capacity of each pool-id, by subnet ID.
		want := map[int]map[int]float64{
			// 192.0.2.10 - 192.0.2.19 and 192.0.2.30 - 192.0.2.34.
			unnumberedPoolsSubnetID: {noPoolID: 15},
			// 198.51.100.10 - 198.51.100.19, and 198.51.100.30 -
			// 198.51.100.34.
			numberedPoolsSubnetID: {firstPoolID: 10, secondPoolID: 5},
		}

		// Act
		stats := statistics(t, client)

		// Assert
		for id, wantPools := range want {
			if got := poolValues(stats, id, totalAddresses); !maps.Equal(got, wantPools) {
				t.Errorf("subnet %d's pool capacities are %v by pool-id, want %v", id, got, wantPools)
			}
		}
	})
	t.Run("each_subnets_pool_capacities_add_up_to_its_own", func(t *testing.T) {
		// While Kea counts them right, a subnet's pool capacities add up to
		// its total-addresses, which is how an export tells the ones Kea
		// counted wrong.

		// Arrange
		want := map[int]float64{unnumberedPoolsSubnetID: 1, numberedPoolsSubnetID: 1}

		// Act
		stats := statistics(t, client)

		// Assert
		assertCapacityMultiples(t, stats, want)
	})
	t.Run("a_lease_counts_against_the_pool_its_address_is_in", func(t *testing.T) {
		// A lease Kea is given counts against the subnet and, when its
		// address is in a pool, against that pool, whatever pool-id the
		// lease holds; one outside every pool counts against the subnet
		// alone.

		// Arrange
		wantPools := map[int]map[int]float64{
			// 192.0.2.10 and 192.0.2.30 in the pools; 192.0.2.100 in
			// neither.
			unnumberedPoolsSubnetID: {noPoolID: 2},
			// 198.51.100.10 and 198.51.100.11 in the first pool,
			// 198.51.100.30 and 198.51.100.31 in the second;
			// 198.51.100.100 in neither.
			numberedPoolsSubnetID: {firstPoolID: 2, secondPoolID: 2},
		}
		wantSubnets := map[int]float64{unnumberedPoolsSubnetID: 3, numberedPoolsSubnetID: 5}

		// Act
		addLeases(t, client, poolLeases...)
		stats := statistics(t, client)

		// Assert
		assertAssigned(t, stats, wantPools, wantSubnets)
	})
	t.Run("subnet4_add_counts_every_existing_pool_again", func(t *testing.T) {
		// subnet4-add counts every pool Kea already had again, on top of
		// what it held: each one's capacity, and the leases Kea holds,
		// counted against the pool-id each lease holds. The subnets' own
		// statistics stay right, and so do the added subnet's.

		// Arrange
		wantMultiples := map[int]float64{unnumberedPoolsSubnetID: 2, numberedPoolsSubnetID: 2, addedSubnet.ID: 1}
		wantPools := map[int]map[int]float64{
			// 2 counted before, and all 3 leases of the subnet, which hold
			// pool-id 0, counted again.
			unnumberedPoolsSubnetID: {noPoolID: 5},
			// Before: 2 in each pool. Again: 198.51.100.10 and
			// 198.51.100.31 under the first pool-id, 198.51.100.30 under
			// the second, and 198.51.100.11 and 198.51.100.100 under
			// pool-id 0, which no pool of the subnet has.
			numberedPoolsSubnetID: {noPoolID: 2, firstPoolID: 4, secondPoolID: 3},
			addedSubnet.ID:        {noPoolID: 0},
		}
		wantSubnets := map[int]float64{unnumberedPoolsSubnetID: 3, numberedPoolsSubnetID: 5, addedSubnet.ID: 0}

		// Act
		addSubnet(t, client, addedSubnet)
		stats := statistics(t, client)

		// Assert
		assertCapacityMultiples(t, stats, wantMultiples)
		assertAssigned(t, stats, wantPools, wantSubnets)
	})
	t.Run("network4_add_counts_every_existing_pool_again", func(t *testing.T) {
		// network4-add counts every pool Kea already had again, as
		// subnet4-add does, and the added network's subnet right.

		// Arrange
		want := map[int]float64{
			unnumberedPoolsSubnetID: 3, numberedPoolsSubnetID: 3, addedSubnet.ID: 2, networkSubnet.ID: 1,
		}

		// Act
		callKea(t, client, "network4-add", map[string]any{
			"shared-networks": []networkDefinition{{Name: addedNetwork, Subnets: []subnetDefinition{networkSubnet}}},
		})
		stats := statistics(t, client)

		// Assert
		assertCapacityMultiples(t, stats, want)
	})
	t.Run("subnet4_update_recounts_every_pool", func(t *testing.T) {
		// subnet4-update removes the statistics of every configured pool
		// before counting them, so it puts right the capacities the add
		// commands counted again, for every subnet, not only the one it
		// updates, and recounts each configured pool's leases by the
		// pool-id each holds, as a full reconfiguration does. A pool-id no
		// pool has keeps what it held and has its leases counted on top.

		// Arrange
		want := map[int]float64{
			unnumberedPoolsSubnetID: 1, numberedPoolsSubnetID: 1, addedSubnet.ID: 1, networkSubnet.ID: 1,
		}
		requireCountedAgain(t, client, unnumberedPoolsSubnetID)
		orphan := poolKey(numberedPoolsSubnetID, noPoolID, assignedAddresses)
		before := statistics(t, client)
		if _, ok := before[orphan]; !ok {
			t.Fatalf("Kea reports no %s, so this property was not exercised", orphan)
		}
		wantOrphan := before[orphan].value + leasesUnderNoPoolID

		// Act
		callKea(t, client, "subnet4-update", map[string]any{"subnet4": []subnetDefinition{addedSubnet}})
		stats := statistics(t, client)

		// Assert
		assertCapacityMultiples(t, stats, want)
		assertConfiguredPools(t, stats, numberedPoolsSubnetID, recountedNumberedPools)
		if got := stats[orphan].value; got != wantOrphan {
			t.Errorf("%s is %v after subnet4-update, want %v: what it held and its %d leases", orphan, got, wantOrphan, leasesUnderNoPoolID)
		}
	})
	t.Run("subnet4_del_counts_every_pool_capacity_right_again", func(t *testing.T) {
		// subnet4-del removes the statistics of every configured pool before
		// counting them, as subnet4-update does, so it too puts right the
		// capacities a subnet4-add before it counted again.

		// Arrange
		want := map[int]float64{
			unnumberedPoolsSubnetID: 1, numberedPoolsSubnetID: 1, addedSubnet.ID: 1, networkSubnet.ID: 1,
		}
		addSubnet(t, client, deletedSubnet)
		requireCountedAgain(t, client, unnumberedPoolsSubnetID)

		// Act
		callKea(t, client, "subnet4-del", map[string]any{"id": deletedSubnet.ID})
		stats := statistics(t, client)

		// Assert
		assertCapacityMultiples(t, stats, want)
	})
	t.Run("config_set_counts_each_pools_leases_by_the_pool_id_they_hold", func(t *testing.T) {
		// A full reconfiguration counts every subnet's pools right again,
		// and counts each lease against the pool-id it holds, not against
		// the pool its address is in: a lease outside every pool counts
		// against pool-id 0, and in a subnet whose pools all have a pool-id,
		// so does a lease stored without one. Pool-id 0 then has assigned
		// addresses and no total-addresses.

		// Arrange
		wantMultiples := map[int]float64{
			unnumberedPoolsSubnetID: 1, numberedPoolsSubnetID: 1, addedSubnet.ID: 1, networkSubnet.ID: 1, keptSubnet.ID: 1,
		}
		// All 3 leases hold pool-id 0, 192.0.2.100 outside both pools
		// included.
		wantUnnumbered := map[int]map[int]float64{unnumberedPoolsSubnetID: {noPoolID: 3}}
		wantSubnets := map[int]float64{unnumberedPoolsSubnetID: 3, numberedPoolsSubnetID: 5}
		addSubnet(t, client, keptSubnet)
		requireCountedAgain(t, client, unnumberedPoolsSubnetID)

		// Act
		reconfigure(t, client)
		stats := statistics(t, client)

		// Assert
		assertCapacityMultiples(t, stats, wantMultiples)
		assertAssigned(t, stats, wantUnnumbered, wantSubnets)
		assertConfiguredPools(t, stats, numberedPoolsSubnetID, recountedNumberedPools)
		if _, ok := stats[poolKey(numberedPoolsSubnetID, noPoolID, assignedAddresses)]; !ok {
			t.Errorf("subnet %d has no %s for pool-id 0, want the leases that hold no pool-id of it counted there", numberedPoolsSubnetID, assignedAddresses)
		}
		if capacity, ok := stats[poolKey(numberedPoolsSubnetID, noPoolID, totalAddresses)]; ok {
			t.Errorf("subnet %d has %s %v for pool-id 0, which no pool of it has", numberedPoolsSubnetID, totalAddresses, capacity.value)
		}
	})
	t.Run("a_pool_id_without_pools_counts_its_leases_again_on_every_full_reconfiguration", func(t *testing.T) {
		// A full reconfiguration, subnet4-update and subnet4-del remove the
		// statistics of configured pools before recounting the leases, and
		// no command removes those of a pool-id no pool has, so its
		// assigned-addresses keeps what it held and has its leases counted
		// on top at every recount; a configured pool's starts again from its
		// leases.

		// Arrange
		before := statistics(t, client)
		orphan := poolKey(numberedPoolsSubnetID, noPoolID, assignedAddresses)
		if _, ok := before[orphan]; !ok {
			t.Fatalf("Kea reports no %s, so this property was not exercised", orphan)
		}
		want := before[orphan].value + leasesUnderNoPoolID
		// All 3 leases of the subnet whose pools have no pool-id.
		wantConfigured := map[int]map[int]float64{unnumberedPoolsSubnetID: {noPoolID: 3}}

		// Act
		reconfigure(t, client)
		after := statistics(t, client)

		// Assert
		if got := after[orphan].value; got != want {
			t.Errorf("%s is %v after config-set, want %v: what it held and its %d leases", orphan, got, want, leasesUnderNoPoolID)
		}
		assertAssigned(t, after, wantConfigured, nil)
	})
	t.Run("config_set_recreates_the_per_pool_counters", func(t *testing.T) {
		// Kea recreates each configured pool's counters on a full
		// reconfiguration, as it does each subnet's (docs/explanation/
		// metrics.md, "Counters Kea resets on reconfiguration"), so an
		// export of them resets on every configuration change. When each
		// was set shows the recreation, which a counter at 0 before and
		// after would not.

		// Arrange
		pools := map[int][]int{
			unnumberedPoolsSubnetID: {noPoolID},
			numberedPoolsSubnetID:   {firstPoolID, secondPoolID},
		}
		before := statistics(t, client)

		// Act
		reconfigure(t, client)
		after := statistics(t, client)

		// Assert
		for subnetID, poolIDs := range pools {
			for _, poolID := range poolIDs {
				for _, counter := range poolCounters {
					key := poolKey(subnetID, poolID, counter)
					was, wasThere := before[key]
					now, isThere := after[key]
					if !wasThere || !isThere || now.at == was.at || now.value != 0 {
						t.Errorf("%s is %v (present %v) before config-set and %v (present %v) after, want it set again at 0",
							key, was, wasThere, now, isThere)
					}
				}
			}
		}
	})
}
