package collect

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for statistics_configured.go: recognising a subnet Kea no longer
// configures, and a pool-id no pool of a subnet has.

func TestOnlyTheAssignedGaugeIsCheckedForARemovedSubnet(t *testing.T) {
	// An unmapped statistic, or one not exported, carries no labels, so the
	// removed-subnet check must not read one, and a subnet's other series
	// stay as Kea reports them whether or not it is configured.
	for name, key := range map[string]string{
		"unmapped":       "some-future-statistic",
		"not exported":   "v4-allocation-fail-classes",
		"a pool's gauge": "subnet[1].pool[0].assigned-addresses",
		"another gauge":  "subnet[1].declined-addresses",
		"another metric": "pkt4-discover-received",
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange: no subnet is configured.
			classified := classifyStatistic(key)
			configured := map[string]struct{}{}

			// Act
			removed := isRemovedSubnetGauge(classified, configured)

			// Assert
			if removed {
				t.Error("isRemovedSubnetGauge = true for a statistic other than the assigned gauge, want false")
			}
		})
	}
}

func TestConfiguredSubnetsAreThoseWithACapacity(t *testing.T) {
	// Kea reports total-addresses only for configured subnets, so that key
	// alone marks a subnet as configured: per-pool and server-wide capacities
	// do not, and a malformed key is no subnet at all. An empty ID is the
	// empty label the classifier gives every key of that subnet.

	// Arrange
	stats := map[string]json.RawMessage{
		"subnet[1].total-addresses":         nil,
		"subnet[1].assigned-addresses":      nil,
		"subnet[7].assigned-addresses":      nil,
		"subnet[12].total-addresses":        nil,
		"subnet[9].pool[0].total-addresses": nil,
		"subnet[5]_total-addresses":         nil,
		"subnet[].total-addresses":          nil,
		"total-addresses":                   nil,
	}

	// Act
	configured := configuredSubnets(stats)

	// Assert
	want := map[string]struct{}{"1": {}, "12": {}, "": {}}
	if !maps.Equal(configured, want) {
		t.Errorf("configuredSubnets = %v, want %v", configured, want)
	}
}

func TestClassifiedLabelsStopWhenTheCallerStops(t *testing.T) {
	// A range over an iterator that goes on yielding after its caller
	// breaks makes the runtime panic, so a caller that wanted only the
	// first configured subnet would crash the scrape.

	// Arrange
	stats := keatest.Statistics[json.RawMessage](t, keatest.StatisticGetAllPoolsReconfigured321)
	var read int

	// Act
	for range classifiedLabels(stats, metricAddressesCapacity) {
		read++
		break
	}

	// Assert
	if read != 1 {
		t.Errorf("read %d labels before breaking, want 1", read)
	}
}

func TestConfiguredPoolsAreThoseWithACapacity(t *testing.T) {
	// Kea reports total-addresses only for a pool-id some pool of the subnet
	// has, so that key alone marks a pool as configured: after a full
	// reconfiguration subnet 2 also has assigned addresses under pool-id 0,
	// which none of its pools has.

	// Arrange
	stats := keatest.Statistics[json.RawMessage](t, keatest.StatisticGetAllPoolsReconfigured321)
	want := map[poolID]struct{}{
		{"1", "0"}: {}, {"2", "7"}: {}, {"2", "9"}: {}, {"3", "0"}: {}, {"4", "0"}: {}, {"6", "0"}: {},
	}

	// Act
	configured := configuredPools(stats)

	// Assert
	if !maps.Equal(configured, want) {
		t.Errorf("configuredPools = %v, want %v", configured, want)
	}
}

func TestOnlyAPoolsGaugesAreLeftOutWhenNoPoolHasItsPoolID(t *testing.T) {
	// A pool-id no pool has collects leases at every recount and only grows,
	// so its assigned and declined gauges are left out; its counters, a
	// configured pool's gauges and the subnet's own are exported as Kea
	// reports them.
	tests := []struct {
		name string
		key  string
		want bool
	}{
		{"assigned of a pool-id no pool has", "subnet[2].pool[0].assigned-addresses", true},
		{"declined of a pool-id no pool has", "subnet[2].pool[0].declined-addresses", true},
		{"a counter of a pool-id no pool has", "subnet[2].pool[0].cumulative-assigned-addresses", false},
		{"assigned of a configured pool", "subnet[2].pool[9].assigned-addresses", false},
		{"the subnet's own assigned", "subnet[2].assigned-addresses", false},
		{"unmapped", "some-future-statistic", false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			configured := map[poolID]struct{}{{"2", "7"}: {}, {"2", "9"}: {}}
			classified := classifyStatistic(testCase.key)

			// Act
			left := isPoolGaugeWithoutCapacity(classified, configured)

			// Assert
			if left != testCase.want {
				t.Errorf("isPoolGaugeWithoutCapacity(%s) = %v, want %v", testCase.key, left, testCase.want)
			}
		})
	}
}
