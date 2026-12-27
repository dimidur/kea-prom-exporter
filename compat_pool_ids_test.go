//go:build compat

package main

// The compatibility check of how Kea counts leases under a pool-id given to a
// pool in use: when a lease moves to it, what a lease that ends before then
// leaves behind, and which lease the memfile database counts under no
// pool-id, on a Kea of its own whose pools get their pool-ids once it holds
// leases; and that an exporter round exports what Kea counts meanwhile. Each
// property is a subtest. docs/explanation/metrics.md, "Leases move to a new
// pool-id late", and the steps of docs/how-to/run.md, "Export per-pool
// statistics", state what these subtests hold Kea to, so a subtest that fails
// on a new Kea says which of them to correct.

import (
	"maps"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"

	"github.com/dimidur/kea-prom-exporter/internal/kea"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	dto "github.com/prometheus/client_model/go"
)

// The subnets of the check: the one whose pools get firstPoolID and
// secondPoolID once Kea holds its leases, and the one whose pools and leases
// have them from the start.
const (
	renumberedSubnetID = 1
	settledSubnetID    = 2
)

// settledSubnet is the subnet whose pools have pool-ids from the start.
var settledSubnet = subnetDefinition{
	ID: settledSubnetID, Subnet: "198.51.100.0/24", Pools: []poolDefinition{
		{Pool: "198.51.100.10 - 198.51.100.19", PoolID: firstPoolID},
		{Pool: "198.51.100.30 - 198.51.100.34", PoolID: secondPoolID},
	},
}

// renumberedSubnet returns the subnet whose pools get pool-ids, with the
// given ones.
func renumberedSubnet(first, second int) subnetDefinition {
	return subnetDefinition{
		ID: renumberedSubnetID, Subnet: "192.0.2.0/24", Pools: []poolDefinition{
			{Pool: "192.0.2.10 - 192.0.2.19", PoolID: first},
			{Pool: "192.0.2.30 - 192.0.2.34", PoolID: second},
		},
	}
}

// renumberedRelay is the address of a relay in renumberedSubnet, outside both
// its pools, that its clients' packets come through.
var renumberedRelay = net.IPv4(192, 0, 2, 1)

// The leases of renumberedSubnet's first pool whose clients send Kea a
// packet: the one its client renews, and the one its client releases.
var (
	renewedLease  = seededLease{Address: "192.0.2.10", MAC: "02:00:00:06:00:01"}
	releasedLease = seededLease{Address: "192.0.2.13", MAC: "02:00:00:06:00:08"}
)

// releasedState is the state Kea holds a released lease in, its
// Lease::STATE_RELEASED.
const releasedState = 3

// renumberedLeases returns the leases of renumberedSubnet, added while its
// pools have no pool-id. In the first pool: renewedLease, releasedLease, one
// never renewed, and a declined one already expired at now. In the second
// pool: one in use, already expired at now.
func renumberedLeases(now time.Time) []seededLease {
	expired := now.Unix() - 1
	return []seededLease{
		renewedLease,
		releasedLease,
		{Address: "192.0.2.11", MAC: "02:00:00:06:00:02"},
		{Address: "192.0.2.12", MAC: "02:00:00:06:00:03", State: declinedState, Expires: expired},
		{Address: "192.0.2.30", MAC: "02:00:00:06:00:04", Expires: expired},
	}
}

// settledLeases are the leases of settledSubnet, each holding the pool-id of
// its pool: one in the first pool, and two in the second, whose pool-id is
// the lower.
var settledLeases = []seededLease{
	{Address: "198.51.100.10", MAC: "02:00:00:06:00:05", PoolID: firstPoolID},
	{Address: "198.51.100.30", MAC: "02:00:00:06:00:06", PoolID: secondPoolID},
	{Address: "198.51.100.31", MAC: "02:00:00:06:00:07", PoolID: secondPoolID},
}

// poolIDsKeaConfig returns keaConfig with the check's two subnets in place of
// its subnets and shared networks, its leases persisted, as poolsKeaConfig
// has them, Kea's timer for expired leases off, so an expired lease stays
// until the check has it reclaimed, and its lease cache off, since a renewal
// answered from the cache leaves the stored lease as it was.
func poolIDsKeaConfig(t *testing.T) []byte {
	t.Helper()
	return editedConfig(t, keaConfig, func(dhcp4 map[string]any) {
		dhcp4["subnet4"] = []subnetDefinition{renumberedSubnet(noPoolID, noPoolID), settledSubnet}
		delete(dhcp4, "shared-networks")
		dhcp4["lease-database"] = map[string]any{"type": "memfile", "persist": true}
		dhcp4["expired-leases-processing"] = map[string]any{"reclaim-timer-wait-time": 0}
		dhcp4["cache-max-age"] = 0
	})
}

// heldLease returns the lease of address as Kea holds it, read through client
// with lease4-get.
func heldLease(t *testing.T, client *kea.Client, address string) seededLease {
	t.Helper()
	return decodeInto[seededLease](t, "lease4-get", callKea(t, client, "lease4-get", map[string]any{"ip-address": address}))
}

// sendAboutLeaseUntil sends Kea, through conn, a packet of the given type
// from the client of lease about it, relayed through renumberedRelay, as
// sendUntil does, until changed holds for the lease as Kea holds it, read
// through client; then it returns Kea's settled statistics. A lease that
// never changes so fails t. Kea has settleAttempts reads, settleInterval
// apart, to act on one packet before the next is sent, since it can count a
// repeated release twice.
func sendAboutLeaseUntil(t *testing.T, conn net.Conn, client *kea.Client, kind dhcpv4.MessageType, lease seededLease, changed func(held seededLease) bool) map[string]sample {
	t.Helper()
	hardware, err := net.ParseMAC(lease.MAC)
	if err != nil {
		t.Fatalf("parse the client's MAC address %s: %v", lease.MAC, err)
	}
	packet, err := dhcpv4.New(
		dhcpv4.WithMessageType(kind),
		dhcpv4.WithHwAddr(hardware),
		dhcpv4.WithClientIP(net.ParseIP(lease.Address)),
		dhcpv4.WithRelay(renumberedRelay))
	if err != nil {
		t.Fatalf("build a %s packet: %v", kind, err)
	}
	acted := func() bool {
		for range settleAttempts {
			if changed(heldLease(t, client, lease.Address)) {
				return true
			}
			time.Sleep(settleInterval)
		}
		return false
	}
	if !sendUntil(t, conn, packet.ToBytes(), acted) {
		t.Fatalf("Kea did not act on %d %s packets about the lease of %s", sendAttempts, kind, lease.Address)
	}
	return settledStatistics(t, client)
}

// exportedPools returns the value of each series of the family called name of
// the subnet with the given ID, by its pool label.
func exportedPools(families []*dto.MetricFamily, name string, subnetID int) map[string]float64 {
	values := map[string]float64{}
	for metric := range promtest.FamilyMetrics(families, name) {
		if labels := promtest.Labels(metric); labels["subnet"] == strconv.Itoa(subnetID) {
			values[labels["pool"]] = promtest.SampleValue(metric)
		}
	}
	return values
}

func TestARealKeaMovesLeasesToANewPoolIDOnlyAtALaterReconfiguration(t *testing.T) {
	// A site that turns the per-pool export on gives pools in use a pool-id,
	// and the documented steps tell it to load its configuration a second
	// time once its leases have been renewed, and how far to trust the counts
	// until then and after. That advice is right only while Kea counts as
	// each subtest says; its name is what a failure reports. The subtests run
	// in order on one Kea, each on the state the ones before it left.

	// Arrange
	settings, container := runKea(t, poolIDsKeaConfig(t))
	client := kea.NewClient(settings, newRecordingTransport(t.ArtifactDir(), http.DefaultTransport))
	conn := dialDHCP(t, container)
	addLeases(t, client, renumberedLeases(time.Now())...)
	addLeases(t, client, settledLeases...)

	// Act: each subtest gives the pools their pool-ids, renews, releases or
	// reclaims leases, runs an exporter round or sets the configuration again.

	// Assert: each property in a subtest of its own.

	t.Run("a_pool_given_a_pool_id_starts_with_none_of_its_leases", func(t *testing.T) {
		// Kea counts a lease under the pool-id it holds, and giving a pool one
		// changes no lease, so the pool's leases stay counted under pool-id 0
		// while the subnet's own counts stay right.

		// Arrange
		wantSubnets := map[int]float64{renumberedSubnetID: 5}
		wantAssigned := map[int]float64{noPoolID: 5, firstPoolID: 0, secondPoolID: 0}
		wantDeclined := map[int]float64{noPoolID: 1, firstPoolID: 0, secondPoolID: 0}
		before := statistics(t, client)
		assertConfiguredPools(t, before, renumberedSubnetID, keatest.AssignedAddresses, map[int]float64{noPoolID: 5})
		assertConfiguredPools(t, before, renumberedSubnetID, keatest.DeclinedAddresses, map[int]float64{noPoolID: 1})

		// Act
		reconfigureWith(t, client, func(dhcp4 map[string]any) {
			dhcp4["subnet4"] = []subnetDefinition{renumberedSubnet(firstPoolID, secondPoolID), settledSubnet}
		})
		stats := statistics(t, client)

		// Assert
		assertAssigned(t, stats, nil, wantSubnets)
		assertConfiguredPools(t, stats, renumberedSubnetID, keatest.AssignedAddresses, wantAssigned)
		assertConfiguredPools(t, stats, renumberedSubnetID, keatest.DeclinedAddresses, wantDeclined)
	})
	t.Run("a_renewal_stores_the_new_pool_id_without_counting_the_lease_under_it", func(t *testing.T) {
		// A renewal makes the lease hold its pool's pool-id, which is what a
		// later recount goes by, but moves no count, so waiting for renewals
		// alone never puts the pool's assigned addresses right.

		// Arrange
		if got := heldLease(t, client, renewedLease.Address).PoolID; got != noPoolID {
			t.Fatalf("the lease of %s holds pool-id %d before its renewal, so this property was not exercised", renewedLease.Address, got)
		}
		holdsNewPoolID := func(held seededLease) bool { return held.PoolID == firstPoolID }
		wantAssigned := map[int]float64{noPoolID: 5, firstPoolID: 0, secondPoolID: 0}

		// Act
		stats := sendAboutLeaseUntil(t, conn, client, dhcpv4.MessageTypeRequest, renewedLease, holdsNewPoolID)

		// Assert
		assertConfiguredPools(t, stats, renumberedSubnetID, keatest.AssignedAddresses, wantAssigned)
	})
	t.Run("a_released_lease_is_taken_off_a_pool_that_never_counted_it", func(t *testing.T) {
		// Kea takes a released lease off the pool its address is in, not off
		// the pool-id it is counted under, so the assigned addresses of a pool
		// given a pool-id go below 0.

		// Arrange
		isReleased := func(held seededLease) bool { return held.State == releasedState }
		wantAssigned := map[int]float64{noPoolID: 5, firstPoolID: -1, secondPoolID: 0}

		// Act
		stats := sendAboutLeaseUntil(t, conn, client, dhcpv4.MessageTypeRelease, releasedLease, isReleased)

		// Assert
		assertAssigned(t, stats, nil, map[int]float64{renumberedSubnetID: 4})
		assertConfiguredPools(t, stats, renumberedSubnetID, keatest.AssignedAddresses, wantAssigned)
	})
	t.Run("an_expired_lease_is_taken_off_a_pool_that_never_counted_it", func(t *testing.T) {
		// Kea takes an expired lease off the pool its address is in too, in
		// code of its own: off assigned for each lease, and off declined as
		// well for a declined one.

		// Arrange: 192.0.2.12, declined, in the first pool, which a release
		// took below 0 already, and 192.0.2.30 in the second.
		wantAssigned := map[int]float64{noPoolID: 5, firstPoolID: -2, secondPoolID: -1}
		wantDeclined := map[int]float64{noPoolID: 1, firstPoolID: -1, secondPoolID: 0}

		// Act
		callKea(t, client, "leases-reclaim", map[string]any{"remove": true})
		stats := statistics(t, client)

		// Assert
		assertAssigned(t, stats, nil, map[int]float64{renumberedSubnetID: 2})
		assertConfiguredPools(t, stats, renumberedSubnetID, keatest.AssignedAddresses, wantAssigned)
		assertConfiguredPools(t, stats, renumberedSubnetID, keatest.DeclinedAddresses, wantDeclined)
	})
	t.Run("an_exporter_round_exports_the_counts_as_kea_reports_them", func(t *testing.T) {
		// The pools' capacities still add up to the subnet's, so the exporter
		// has nothing to tell these counts from right ones by, and exports
		// them, below 0 included.

		// Arrange
		runner, _, _ := newCompatRound(t, settings, newRecordingTransport(t.ArtifactDir(), http.DefaultTransport), poolStatisticsOn)
		first, second := strconv.Itoa(firstPoolID), strconv.Itoa(secondPoolID)
		want := map[string]map[string]float64{
			"kea_dhcp4_addresses_capacity_by_pool": {first: 10, second: 5},
			"kea_dhcp4_addresses_assigned_by_pool": {first: -2, second: -1},
			"kea_dhcp4_addresses_declined_by_pool": {first: -1, second: 0},
		}

		// Act
		families := gatherRound(t, runner, settings)

		// Assert
		for name, wantPools := range want {
			if got := exportedPools(families, name, renumberedSubnetID); !maps.Equal(got, wantPools) {
				t.Errorf("%s of subnet %d is %v by pool, want %v", name, renumberedSubnetID, got, wantPools)
			}
		}
	})
	t.Run("a_later_reconfiguration_counts_the_leases_renewed_since", func(t *testing.T) {
		// Setting the configuration again counts the renewed lease under its
		// pool's pool-id and drops the counts below 0; a lease not renewed
		// since still counts under pool-id 0, which is why the second load
		// waits for every lease to be renewed or to end.

		// Arrange: pool-id 0 keeps the 5 it held, and counts 192.0.2.11 on
		// top.
		wantAssigned := map[int]float64{noPoolID: 6, firstPoolID: 1, secondPoolID: 0}
		wantDeclined := map[int]float64{firstPoolID: 0, secondPoolID: 0}
		wantSubnets := map[int]float64{renumberedSubnetID: 2}

		// Act
		reconfigure(t, client)
		stats := statistics(t, client)

		// Assert
		assertAssigned(t, stats, nil, wantSubnets)
		assertConfiguredPools(t, stats, renumberedSubnetID, keatest.AssignedAddresses, wantAssigned)
		assertConfiguredPools(t, stats, renumberedSubnetID, keatest.DeclinedAddresses, wantDeclined)
	})
	t.Run("memfile_counts_one_lease_of_the_lowest_pool_id_under_none", func(t *testing.T) {
		// In a subnet whose leases all hold a pool-id, a recount of the
		// memfile database counts one lease of the lowest pool-id under
		// pool-id 0, so that pool stays one short however often the
		// configuration is loaded, while the subnet's own count is right. A
		// lease that held no pool-id would give the same counts rightly, so
		// each is checked to hold one.

		// Arrange
		for _, lease := range settledLeases {
			if heldLease(t, client, lease.Address).PoolID == noPoolID {
				t.Fatalf("the lease of %s holds no pool-id, so this property was not exercised", lease.Address)
			}
		}
		orphan := keatest.PoolKey(settledSubnetID, noPoolID, keatest.AssignedAddresses)
		wantOrphan := statistics(t, client)[orphan].value + 1
		// 198.51.100.10 under the first pool-id, and only one of
		// 198.51.100.30 and 198.51.100.31 under the second.
		wantAssigned := map[int]float64{firstPoolID: 1, secondPoolID: 1}

		// Act
		reconfigure(t, client)
		stats := statistics(t, client)

		// Assert
		assertAssigned(t, stats, nil, map[int]float64{settledSubnetID: 3})
		assertConfiguredPools(t, stats, settledSubnetID, keatest.AssignedAddresses, wantAssigned)
		if got := stats[orphan].value; got != wantOrphan {
			t.Errorf("%s is %v after config-set, want %v: what it held and one lease more", orphan, got, wantOrphan)
		}
	})
}
