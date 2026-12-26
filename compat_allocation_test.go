//go:build compat

package main

// The compatibility check of Kea's per-subnet allocation-failure
// statistics: which keys Kea reports for a subnet and from when, which
// subnet a failure counts against, and what keeps them, on a Kea of its own
// whose pools the test fills before sending it DHCPDISCOVER packets; and
// what an exporter round exports for them. Each property is a subtest; the
// replies are saved to the test's t.ArtifactDir(), formatted as fixtures,
// for captures to be taken from.

import (
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/kea"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	dto "github.com/prometheus/client_model/go"
)

// The keys Kea counts a failed allocation under, after subnet[N]., each also
// counted server-wide under the same name: by scope, as a subnet outside any
// shared network or as a shared network; by cause, as attempts exhausted or
// as no pools; and by client class.
const (
	failedInSubnet        = "v4-allocation-fail-subnet"
	failedInSharedNetwork = "v4-allocation-fail-shared-network"
	failedAfterAttempts   = "v4-allocation-fail"
	failedWithNoPools     = "v4-allocation-fail-no-pools"
	failedByClass         = "v4-allocation-fail-classes"
)

// allocationFailureKeys are every key Kea counts a failed allocation under.
var allocationFailureKeys = []string{
	failedInSubnet, failedInSharedNetwork, failedAfterAttempts, failedWithNoPools, failedByClass,
}

// exportedFailureFamilies are the exporter's per-subnet allocation-failure
// families, each with the label it partitions the failures by, and
// exportedFailureKeys the Kea key each value of that label stands for,
// written out here rather than read from the exporter's mapping, so a
// mapping bug cannot agree with itself.
var (
	exportedFailureFamilies = map[string]string{
		"kea_dhcp4_allocation_failures_by_subnet_and_scope_total": "scope",
		"kea_dhcp4_allocation_failures_by_subnet_and_cause_total": "cause",
	}
	exportedFailureKeys = map[string]string{
		"subnet":             failedInSubnet,
		"shared-network":     failedInSharedNetwork,
		"attempts-exhausted": failedAfterAttempts,
		"no-pools":           failedWithNoPools,
	}
)

// poolLessSubnetID and poolLessPrefix are the subnet the test adds with
// subnet4-add, with no pools: an ID no subnet of keaConfig has, and a prefix
// from RFC 5737's documentation ranges none of them overlaps.
const poolLessSubnetID = 5

var poolLessPrefix = netip.MustParsePrefix("198.51.100.0/24")

// The clients that send the DHCPDISCOVER packets, one per subtest that
// sends any, so no client has a lease or an earlier failure of its own.
const (
	standaloneClient    = "02:00:00:04:00:01"
	poolLessClient      = "02:00:00:04:00:02"
	sharedNetworkClient = "02:00:00:04:00:03"
)

// Kea counts a failure in several updates that no statistic-get-all waits
// for, so settledStatistics reads Kea's statistics up to settleAttempts
// times, settleInterval apart, until two reads in a row agree.
const (
	settleAttempts = 10
	settleInterval = 100 * time.Millisecond
)

// addressPool is the range of addresses a subnet hands out, both ends
// included.
type addressPool struct {
	first, last netip.Addr
}

// contains reports whether address is in the pool; the zero pool, a
// subnet's without one, holds no address.
func (p addressPool) contains(address netip.Addr) bool {
	return p.first.IsValid() && p.first.Compare(address) <= 0 && address.Compare(p.last) <= 0
}

// pooledSubnet is a subnet as the test fills it and relays to it: its ID,
// its prefix, its shared network ("" for none) and its one pool.
type pooledSubnet struct {
	id      int
	prefix  netip.Prefix
	network string
	pool    addressPool
}

// pooledSubnets returns each subnet of keaConfig, its own and then its
// shared networks', in that order, read from keaConfig so the test fills
// exactly the pools Kea hands out from; a subnet without exactly one pool
// written as "first - last" fails t.
func pooledSubnets(t *testing.T) []pooledSubnet {
	t.Helper()
	type subnet struct {
		ID     int    `json:"id"`
		Subnet string `json:"subnet"`
		Pools  []struct {
			Pool string `json:"pool"`
		} `json:"pools"`
	}
	var config struct {
		Dhcp4 struct {
			Subnets  []subnet `json:"subnet4"`
			Networks []struct {
				Name    string   `json:"name"`
				Subnets []subnet `json:"subnet4"`
			} `json:"shared-networks"`
		} `json:"Dhcp4"`
	}
	if err := json.Unmarshal(keaConfig, &config); err != nil {
		t.Fatalf("decode the compatibility Kea's configuration: %v", err)
	}
	type withNetwork struct {
		subnet
		network string
	}
	var subnets []withNetwork
	for _, own := range config.Dhcp4.Subnets {
		subnets = append(subnets, withNetwork{subnet: own})
	}
	for _, network := range config.Dhcp4.Networks {
		for _, member := range network.Subnets {
			subnets = append(subnets, withNetwork{subnet: member, network: network.Name})
		}
	}
	pooled := make([]pooledSubnet, 0, len(subnets))
	for _, configured := range subnets {
		prefix, err := netip.ParsePrefix(configured.Subnet)
		if err != nil || len(configured.Pools) != 1 {
			t.Fatalf("subnet %d of keaConfig, %s with pools %v, is not one prefix with one pool", configured.ID, configured.Subnet, configured.Pools)
		}
		first, last, found := strings.Cut(configured.Pools[0].Pool, "-")
		firstAddress, firstErr := netip.ParseAddr(strings.TrimSpace(first))
		lastAddress, lastErr := netip.ParseAddr(strings.TrimSpace(last))
		if !found || firstErr != nil || lastErr != nil {
			t.Fatalf("subnet %d of keaConfig has the pool %q, want first - last", configured.ID, configured.Pools[0].Pool)
		}
		pooled = append(pooled, pooledSubnet{
			id: configured.ID, prefix: prefix, network: configured.network, pool: addressPool{firstAddress, lastAddress},
		})
	}
	return pooled
}

// standaloneSubnet returns the first of subnets outside any shared network,
// the one whose pool the test fills; none fails t.
func standaloneSubnet(t *testing.T, subnets []pooledSubnet) pooledSubnet {
	t.Helper()
	for _, subnet := range subnets {
		if subnet.network == "" {
			return subnet
		}
	}
	t.Fatal("keaConfig has no subnet outside a shared network")
	return pooledSubnet{}
}

// networkSubnets returns the subnets of the shared network of the first of
// subnets in one, in their order; fewer than two fail t, since a failure in
// a network of one subnet could count against no other.
func networkSubnets(t *testing.T, subnets []pooledSubnet) []pooledSubnet {
	t.Helper()
	var members []pooledSubnet
	for _, subnet := range subnets {
		if subnet.network != "" && (len(members) == 0 || subnet.network == members[0].network) {
			members = append(members, subnet)
		}
	}
	if len(members) < 2 {
		t.Fatalf("keaConfig's first shared network has %d subnets, want two or more", len(members))
	}
	return members
}

// subnetIDs returns the IDs of subnets, in their order.
func subnetIDs(subnets []pooledSubnet) []int {
	ids := make([]int, 0, len(subnets))
	for _, subnet := range subnets {
		ids = append(ids, subnet.id)
	}
	return ids
}

// relayOf returns the address a relay in subnet sends from, the first after
// its prefix's own, which Kea selects subnet by; one in its pool fails t,
// since Kea could hand it out.
func relayOf(t *testing.T, subnet pooledSubnet) net.IP {
	t.Helper()
	relay := subnet.prefix.Addr().Next()
	if subnet.pool.contains(relay) {
		t.Fatalf("the relay address %s of subnet %d is in its pool %s - %s", relay, subnet.id, subnet.pool.first, subnet.pool.last)
	}
	return net.IP(relay.AsSlice())
}

// subnetKey is Kea's name for the statistic key of the subnet with the
// given ID.
func subnetKey(id int, key string) string {
	return fmt.Sprintf("subnet[%d].%s", id, key)
}

// subnetFailures returns the allocation-failure keys of the subnet with the
// given ID in stats, by key.
func subnetFailures(stats map[string]sample, id int) map[string]sample {
	failures := map[string]sample{}
	for _, key := range allocationFailureKeys {
		if value, ok := stats[subnetKey(id, key)]; ok {
			failures[key] = value
		}
	}
	return failures
}

// exportedFailures returns the series of exportedFailureFamilies in
// families, each by the Kea key of its subnet it stands for, such as
// subnet[1].v4-allocation-fail; a label value exportedFailureKeys lacks
// fails t.
func exportedFailures(t *testing.T, families []*dto.MetricFamily) map[string]float64 {
	t.Helper()
	exported := map[string]float64{}
	for family, label := range exportedFailureFamilies {
		for metric := range promtest.FamilyMetrics(families, family) {
			labels := promtest.Labels(metric)
			key, known := exportedFailureKeys[labels[label]]
			if !known {
				t.Fatalf("%s has the %s %q, which stands for no Kea key", family, label, labels[label])
			}
			exported[fmt.Sprintf("subnet[%s].%s", labels["subnet"], key)] = promtest.SampleValue(metric)
		}
	}
	return exported
}

// wantedFailures returns, by key, what an export of the per-subnet
// allocation failures of the subnets with the given IDs holds for stats:
// Kea's value of each key exportedFailureKeys names, or 0 where Kea reports
// none.
func wantedFailures(stats map[string]sample, ids []int) map[string]float64 {
	wanted := map[string]float64{}
	for _, id := range ids {
		for _, key := range exportedFailureKeys {
			wanted[subnetKey(id, key)] = stats[subnetKey(id, key)].value
		}
	}
	return wanted
}

// settledStatistics returns Kea's statistics, read through client, once two
// reads in a row agree, values and times alike, so no failure is read half
// counted; statistics that never settle fail t.
func settledStatistics(t *testing.T, client *kea.Client) map[string]sample {
	t.Helper()
	last := statistics(t, client)
	for range settleAttempts {
		time.Sleep(settleInterval)
		next := statistics(t, client)
		if maps.Equal(next, last) {
			return next
		}
		last = next
	}
	t.Fatalf("Kea's statistics still changed after %d reads %v apart", settleAttempts, settleInterval)
	return nil
}

// fillPool adds a lease in use for every address of pool to Kea through
// client, each with a MAC address of its own, so no address of it is left to
// hand out.
func fillPool(t *testing.T, client *kea.Client, pool addressPool) {
	t.Helper()
	for address := pool.first; pool.contains(address); address = address.Next() {
		octets := address.As4()
		addLeases(t, client, seededLease{
			Address: address.String(),
			MAC:     fmt.Sprintf("02:00:00:03:%02x:%02x", octets[2], octets[3]),
		})
	}
}

// sendDiscoverUntil sends Kea, through conn, a DHCPDISCOVER from the client
// with the MAC address mac relayed through relay, as sendUntil does, until
// the class failures of the subnets with the given IDs, the key Kea counts a
// failure under last, read through client, are above 0; then it returns
// Kea's settled statistics. A failure Kea never counts fails t.
func sendDiscoverUntil(t *testing.T, conn net.Conn, client *kea.Client, mac string, relay net.IP, ids ...int) map[string]sample {
	t.Helper()
	hardware, err := net.ParseMAC(mac)
	if err != nil {
		t.Fatalf("parse the client's MAC address %s: %v", mac, err)
	}
	discover, err := dhcpv4.NewDiscovery(hardware, dhcpv4.WithRelay(relay))
	if err != nil {
		t.Fatalf("build a DHCPDISCOVER: %v", err)
	}
	counted := func() bool {
		stats := statistics(t, client)
		var failures float64
		for _, id := range ids {
			failures += stats[subnetKey(id, failedByClass)].value
		}
		return failures > 0
	}
	if !sendUntil(t, conn, discover.ToBytes(), counted) {
		t.Fatalf("Kea counted no failure for %d DHCPDISCOVER packets from %s through %s", sendAttempts, mac, relay)
	}
	return settledStatistics(t, client)
}

func TestARealKeaCountsAllocationFailuresAsAPerSubnetExportNeeds(t *testing.T) {
	// Kea's per-subnet allocation failures, held to each property an export
	// of them, with 0 for every configured subnet Kea has not yet counted a
	// failure for, would depend on. Each subtest is one property; its name
	// is what a failure reports. One Kea serves every subtest, started here
	// since a container per property would multiply the run's time, and
	// apart from the other tests' Kea, whose leases this one's full pools
	// would change. The subtests run in order: some add failures, add or
	// remove a subnet, or set the configuration again, so each runs on the
	// state the ones before it left. The Kea is given a dropped packet too,
	// so the statistic-get-all its exporter round records is a capture with
	// both failures and a drop (keatest.StatisticGetAllWithFailures321).

	// Arrange
	settings, container := runKea(t, keaConfigWith(t, collect.SubnetCommandsHook))
	client := kea.NewClient(settings, newRecordingTransport(t.ArtifactDir(), http.DefaultTransport))
	seedDrop(t, container, client)
	conn := dialDHCP(t, container)
	subnets := pooledSubnets(t)
	standalone := standaloneSubnet(t, subnets)
	network := networkSubnets(t, subnets)
	poolLess := pooledSubnet{id: poolLessSubnetID, prefix: poolLessPrefix}
	everyID := append(subnetIDs(subnets), poolLess.id)

	// Act: each subtest fills pools and sends DHCPDISCOVER packets to the
	// Kea above, or changes its configuration.

	// Assert: each property in a subtest of its own.

	t.Run("a_healthy_kea_reports_no_per_subnet_allocation_failure", func(t *testing.T) {
		// Kea reports a subnet's failure keys only from its first failure,
		// and the server-wide ones from startup, as
		// docs/explanation/metrics.md, "Per-subnet allocation failures start
		// at 0", says. An export with 0 for a configured subnet needs
		// both: a Kea that started a subnet's keys at 0 would need no
		// zeros, and one that left out the server-wide ones would need them
		// there too.

		// Arrange: the parent's Kea, which has had no DHCP traffic.

		// Act
		stats := statistics(t, client)

		// Assert
		for _, id := range subnetIDs(subnets) {
			if _, ok := stats[subnetKey(id, "total-addresses")]; !ok {
				t.Errorf("Kea reports no total-addresses for subnet %d, a configured subnet's mark", id)
			}
			if failures := subnetFailures(stats, id); len(failures) > 0 {
				t.Errorf("Kea reports allocation failures for subnet %d before any traffic: %v", id, failures)
			}
		}
		for _, key := range allocationFailureKeys {
			if got, ok := stats[key]; !ok || got.value != 0 {
				t.Errorf("Kea reports the server-wide %s as %v (present %v), want 0 from startup", key, got.value, ok)
			}
		}
	})
	t.Run("an_exporter_round_exports_each_configured_subnets_failures_at_zero", func(t *testing.T) {
		// Kea has reported no subnet's failures yet, so the exporter's
		// per-subnet series are its own zeros, one for each scope and
		// cause of each subnet Kea is configured with.

		// Arrange
		runner, _, _ := newCompatRound(t, settings, newRecordingTransport(t.ArtifactDir(), http.DefaultTransport))
		want := wantedFailures(map[string]sample{}, subnetIDs(subnets))

		// Act
		got := exportedFailures(t, gatherRound(t, runner, settings))

		// Assert
		if !maps.Equal(got, want) {
			t.Errorf("the exporter's per-subnet failures are %v, want %v", got, want)
		}
	})
	t.Run("a_failure_in_a_full_subnet_counts_against_it_by_subnet_scope_and_attempts", func(t *testing.T) {
		// A client of a subnet outside any shared network whose pool is
		// full fails once by scope, as a subnet, and once by cause, as its
		// attempts exhausted, each counted against that subnet, so an
		// export's two partitions each count the failure once. It is
		// counted by class too, which is why the by-class count is not
		// exported (docs/explanation/metrics.md, "Allocation failures are
		// two metrics").

		// Arrange
		fillPool(t, client, standalone.pool)

		// Act
		stats := sendDiscoverUntil(t, conn, client, standaloneClient, relayOf(t, standalone), standalone.id)
		failures := subnetFailures(stats, standalone.id)

		// Assert
		counted := failures[failedInSubnet].value
		if counted <= 0 {
			t.Fatalf("subnet %d's failures are %v, want %s above 0", standalone.id, failures, failedInSubnet)
		}
		for _, key := range []string{failedAfterAttempts, failedByClass} {
			if failures[key].value != counted {
				t.Errorf("subnet %d's %s is %v, want %v, its failures by scope", standalone.id, key, failures[key].value, counted)
			}
		}
		for _, key := range []string{failedInSharedNetwork, failedWithNoPools} {
			if got, ok := failures[key]; ok {
				t.Errorf("subnet %d has %s %v, want none: it is in no shared network and has a pool", standalone.id, key, got.value)
			}
		}
	})
	t.Run("a_failure_in_a_subnet_without_pools_counts_as_no_pools", func(t *testing.T) {
		// A client of a subnet with no pool fails with no attempt made,
		// which Kea counts as no pools, not as attempts exhausted, so an
		// export's two causes partition the failures.

		// Arrange
		callKea(t, client, "subnet4-add", map[string]any{
			"subnet4": []map[string]any{{"id": poolLess.id, "subnet": poolLess.prefix.String()}},
		})

		// Act
		stats := sendDiscoverUntil(t, conn, client, poolLessClient, relayOf(t, poolLess), poolLess.id)
		failures := subnetFailures(stats, poolLess.id)

		// Assert
		counted := failures[failedWithNoPools].value
		if counted <= 0 {
			t.Fatalf("the added subnet's failures are %v, want %s above 0", failures, failedWithNoPools)
		}
		if failures[failedInSubnet].value != counted {
			t.Errorf("the added subnet's %s is %v, want %v, its failures with no pool", failedInSubnet, failures[failedInSubnet].value, counted)
		}
		if got, ok := failures[failedAfterAttempts]; ok {
			t.Errorf("the added subnet has %s %v, want none: no attempt was made", failedAfterAttempts, got.value)
		}
	})
	t.Run("a_failure_in_a_full_shared_network_counts_against_one_of_its_subnets", func(t *testing.T) {
		// A client of a shared network whose pools are all full tries each
		// subnet of it in turn, starting from the one its relay selects,
		// or from the one Kea last picked an address in when that is more
		// recent, and its failure counts against the last one it tried; so
		// which subnet carries a failure can change from one failure to
		// the next, and an export's per-subnet failures inside a network
		// mean something only summed over it. Each counts once by scope,
		// as a shared network, never as a subnet.

		// Arrange
		for _, member := range network {
			fillPool(t, client, member.pool)
		}

		// Act
		stats := sendDiscoverUntil(t, conn, client, sharedNetworkClient, relayOf(t, network[0]), subnetIDs(network)...)

		// Assert
		var inNetwork float64
		for _, id := range subnetIDs(network) {
			inNetwork += stats[subnetKey(id, failedInSharedNetwork)].value
			if got, ok := stats[subnetKey(id, failedInSubnet)]; ok {
				t.Errorf("subnet %d has %s %v, want none: it is in a shared network", id, failedInSubnet, got.value)
			}
		}
		if want := stats[failedInSharedNetwork].value; inNetwork != want || want <= 0 {
			t.Errorf("the network's subnets have %v %s, want the server-wide %v, above 0", inNetwork, failedInSharedNetwork, want)
		}
	})
	t.Run("an_exporter_round_exports_keas_per_subnet_failures", func(t *testing.T) {
		// After failures in a subnet of its own, one without pools and a
		// shared network, the exporter's per-subnet series are Kea's
		// counts where Kea reports them and 0 for the rest, for every
		// configured subnet.

		// Arrange
		runner, _, _ := newCompatRound(t, settings, newRecordingTransport(t.ArtifactDir(), http.DefaultTransport))
		want := wantedFailures(settledStatistics(t, client), everyID)

		// Act
		got := exportedFailures(t, gatherRound(t, runner, settings))

		// Assert
		if !maps.Equal(got, want) {
			t.Errorf("the exporter's per-subnet failures are %v, want Kea's %v", got, want)
		}
	})
	t.Run("the_per_subnet_failures_add_up_to_the_server_wide_ones", func(t *testing.T) {
		// Kea counts each failure server-wide and against one subnet, so a
		// sum over subnets equals the server-wide count: the two levels
		// are the same failures, which an export must never add together.

		// Arrange: the failures the subtests above caused, in keaConfig's
		// subnets and the one added.

		// Act
		stats := settledStatistics(t, client)

		// Assert
		for _, key := range allocationFailureKeys {
			if stats[key].value <= 0 {
				t.Errorf("Kea's server-wide %s is %v, want above 0: the subtests above count every key", key, stats[key].value)
			}
			var sum float64
			for _, id := range everyID {
				sum += stats[subnetKey(id, key)].value
			}
			if sum != stats[key].value {
				t.Errorf("the per-subnet %s add up to %v, want the server-wide %v", key, sum, stats[key].value)
			}
		}
	})
	t.Run("a_configuration_change_keeps_the_failures", func(t *testing.T) {
		// Kea deletes and recreates a subnet's lease counters on every
		// configuration change (docs/explanation/metrics.md, "Counters Kea
		// resets on reconfiguration") but leaves its failure keys as they
		// are, so an export's zeros never stand in for a failure count
		// across a change. The cumulative-assigned-addresses Kea recreates
		// is the control that the change took place.

		// Arrange
		before := settledStatistics(t, client)
		config := decodeInto[map[string]any](t, "config-get", callKea(t, client, "config-get", nil))
		recreated := subnetKey(standalone.id, "cumulative-assigned-addresses")

		// Act
		callKea(t, client, "config-set", map[string]any{"Dhcp4": config["Dhcp4"]})
		after := settledStatistics(t, client)

		// Assert
		was, wasThere := before[recreated]
		now, isThere := after[recreated]
		if !wasThere || !isThere || now.at == was.at {
			t.Fatalf("Kea did not recreate %s on config-set: %v (present %v) before, %v (present %v) after", recreated, was, wasThere, now, isThere)
		}
		failed := 0
		for _, id := range everyID {
			want := subnetFailures(before, id)
			if len(want) > 0 {
				failed++
			}
			if got := subnetFailures(after, id); !maps.Equal(got, want) {
				t.Errorf("subnet %d's failures are %v after config-set, want %v as before", id, got, want)
			}
		}
		if failed == 0 {
			t.Error("no subnet had failures before config-set: the subtests above count them")
		}
	})
	t.Run("removing_a_subnet_keeps_its_failures", func(t *testing.T) {
		// Kea keeps a removed subnet's failure keys until it restarts,
		// while its total-addresses goes with it; an export that reports
		// them as Kea does keeps its per-subnet sums equal to the
		// server-wide ones, and stops its zeros for the subnet with its
		// total-addresses.

		// Arrange
		before := settledStatistics(t, client)

		// Act
		callKea(t, client, "subnet4-del", map[string]any{"id": standalone.id})
		after := settledStatistics(t, client)

		// Assert
		if _, ok := after[subnetKey(standalone.id, "total-addresses")]; ok {
			t.Fatalf("Kea still reports subnet %d's total-addresses after subnet4-del", standalone.id)
		}
		if got, want := subnetFailures(after, standalone.id), subnetFailures(before, standalone.id); len(want) == 0 || !maps.Equal(got, want) {
			t.Errorf("subnet %d's failures are %v after subnet4-del, want %v as before, not none", standalone.id, got, want)
		}
	})
}
