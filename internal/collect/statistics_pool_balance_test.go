package collect

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for statistics_pool_balance.go: telling apart a subnet whose pools
// Kea has counted again.

func TestASubnetIsUnbalancedWhileItsPoolsCountItsCapacityAgain(t *testing.T) {
	// After a subnet4-add Kea counts every existing pool's capacity again, so
	// a subnet's pools add up to more than its own capacity until a recount
	// puts them right; the captures hold each state, and a subnet without
	// pools has nothing to compare.
	tests := []struct {
		name    string
		capture string
		want    map[string]poolBalance
	}{
		{"after a full reconfiguration", keatest.StatisticGetAllPoolsReconfigured321, map[string]poolBalance{}},
		{
			"right after a subnet4-add", keatest.StatisticGetAllPoolsAfterSubnet4Add321,
			map[string]poolBalance{"1": {subnet: 15, pools: 30, read: true}, "2": {subnet: 15, pools: 30, read: true}},
		},
		{
			"after a subnet4-add of a subnet without pools", keatest.StatisticGetAllWithFailures321,
			map[string]poolBalance{
				"1": {subnet: 11, pools: 22, read: true}, "2": {subnet: 4094, pools: 8188, read: true},
				"3": {subnet: 11, pools: 22, read: true}, "4": {subnet: 11, pools: 22, read: true},
			},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			stats := keatest.Statistics[json.RawMessage](t, testCase.capture)

			// Act
			unbalanced := unbalancedSubnets(stats)

			// Assert
			if !maps.Equal(unbalanced, testCase.want) {
				t.Errorf("unbalancedSubnets = %v, want %v", unbalanced, testCase.want)
			}
		})
	}
}

func TestASubnetWhoseCapacityCannotBeReadIsUnbalanced(t *testing.T) {
	// Nothing shows the pools of a subnet are right when its own capacity,
	// or one of its pools', is not a number Kea reports, so the subnet's
	// pool gauges are not trusted; the capture as Kea sent it is the case
	// that must stay balanced.
	tests := []struct {
		name string
		edit func(stats map[string]any)
		want []string
	}{
		{"the capture as Kea sent it", func(map[string]any) {}, nil},
		{"subnet 1 without its total-addresses", func(stats map[string]any) { delete(stats, "subnet[1].total-addresses") }, []string{"1"}},
		{"a pool capacity of subnet 2 that is not a number", func(stats map[string]any) {
			stats["subnet[2].pool[9].total-addresses"] = keaSamples("text")
		}, []string{"2"}},
		{"a subnet capacity of subnet 3 with no value", func(stats map[string]any) {
			stats["subnet[3].total-addresses"] = []any{}
		}, []string{"3"}},
		{"subnet 4's own and pool capacities both not numbers", func(stats map[string]any) {
			stats["subnet[4].total-addresses"] = keaSamples("text")
			stats["subnet[4].pool[0].total-addresses"] = keaSamples("text")
		}, []string{"4"}},
		{"subnet 6 without its total-addresses and with pools of no capacity", func(stats map[string]any) {
			delete(stats, "subnet[6].total-addresses")
			stats["subnet[6].pool[0].total-addresses"] = keaSamples(0)
		}, []string{"6"}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			arguments := keatest.DerivedArguments(t, keatest.StatisticGetAllPoolsReconfigured321, testCase.edit)
			var stats map[string]json.RawMessage
			if err := json.Unmarshal(arguments, &stats); err != nil {
				t.Fatalf("decode the derived capture: %v", err)
			}

			// Act
			unbalanced := slices.Sorted(maps.Keys(unbalancedSubnets(stats)))

			// Assert
			if !slices.Equal(unbalanced, testCase.want) {
				t.Errorf("the unbalanced subnets are %v, want %v", unbalanced, testCase.want)
			}
		})
	}
}

func TestOnlyThePoolCapacityAndAssignedGaugesOfAnUnbalancedSubnetAreLeftOut(t *testing.T) {
	// Kea counts again a pool's capacity and its assigned addresses, so
	// those two are left out for an unbalanced subnet; its declined gauge
	// and counters, the subnet's own gauges and a balanced subnet's pools
	// are exported as Kea reports them.
	tests := []struct {
		name string
		key  string
		want bool
	}{
		{"capacity of a pool of an unbalanced subnet", "subnet[1].pool[0].total-addresses", true},
		{"assigned of a pool of an unbalanced subnet", "subnet[1].pool[0].assigned-addresses", true},
		{"declined of a pool of an unbalanced subnet", "subnet[1].pool[0].declined-addresses", false},
		{"a counter of a pool of an unbalanced subnet", "subnet[1].pool[0].cumulative-assigned-addresses", false},
		{"the unbalanced subnet's own capacity", "subnet[1].total-addresses", false},
		{"capacity of a pool of a balanced subnet", "subnet[3].pool[0].total-addresses", false},
		{"unmapped", "some-future-statistic", false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			unbalanced := map[string]poolBalance{"1": {subnet: 15, pools: 30, read: true}}
			classified := classifyStatistic(testCase.key)

			// Act
			left := isUnbalancedPoolGauge(classified, unbalanced)

			// Assert
			if left != testCase.want {
				t.Errorf("isUnbalancedPoolGauge(%s) = %v, want %v", testCase.key, left, testCase.want)
			}
		})
	}
}
