package keatest

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/tbtest"
)

// Tests for subnet_statistics.go: what a test reads of Kea's subnets and
// their pools from Kea's statistics.

func TestSubnetValuesAreOneStatisticOfEachSubnetAndNotOfItsPools(t *testing.T) {
	// A test counting subnets by a statistic counts each subnet once; one
	// counted again for each of its pools, or for a server-wide value, would
	// count pools as subnets. Subnet 5 was removed and has no
	// assigned-addresses.

	// Arrange
	newest := NewestValues(t, StatisticGetAllPoolsReconfigured321)
	want := map[int]float64{1: 3, 2: 5, 3: 0, 4: 0, 6: 0}

	// Act
	got := SubnetValues(newest, AssignedAddresses)

	// Assert
	if !maps.Equal(got, want) {
		t.Errorf("the subnets have %s %v by subnet ID, want %v", AssignedAddresses, got, want)
	}
}

func TestPoolStatisticsAreEachPoolIDsStatisticsInItsSubnet(t *testing.T) {
	// Each pool-id's statistics are its own subnet's: pool-id 0 of subnet 1
	// and pool-id 0 of subnet 2 are different pools. Right after a
	// subnet4-add, subnet 2's pool-id 0 has assigned addresses and nothing
	// else.

	// Arrange
	newest := NewestValues(t, StatisticGetAllPoolsAfterSubnet4Add321)
	wantPools := []Pool{{1, 0}, {2, 0}, {2, 7}, {2, 9}, {3, 0}}
	wantOrphan := map[string]float64{AssignedAddresses: 2}

	// Act
	pools := PoolStatistics(newest)

	// Assert
	got := slices.SortedFunc(maps.Keys(pools), func(left, right Pool) int {
		if left.SubnetID != right.SubnetID {
			return left.SubnetID - right.SubnetID
		}
		return left.PoolID - right.PoolID
	})
	if !slices.Equal(got, wantPools) {
		t.Errorf("the pools are %v, want %v", got, wantPools)
	}
	if orphan := pools[Pool{SubnetID: 2, PoolID: 0}]; !reflect.DeepEqual(orphan, wantOrphan) {
		t.Errorf("subnet 2's pool-id 0 has %v, want %v", orphan, wantOrphan)
	}
}

func TestPoolValuesAreOneStatisticOfEachPoolIDOfOneSubnet(t *testing.T) {
	// A test compares one statistic across a subnet's pool-ids; a value of
	// another subnet or statistic among them would compare the wrong pools.
	tests := []struct {
		name      string
		subnetID  int
		statistic string
		want      map[int]float64
	}{
		{"assigned in a subnet with a pool-id that has no capacity", 2, AssignedAddresses, map[int]float64{0: 14, 7: 1, 9: 2}},
		{"capacity in the same subnet", 2, TotalAddresses, map[int]float64{7: 5, 9: 10}},
		{"capacity of pools without a pool-id", 1, TotalAddresses, map[int]float64{0: 15}},
		{"a removed subnet, which has no pools", 5, TotalAddresses, map[int]float64{}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			newest := NewestValues(t, StatisticGetAllPoolsReconfigured321)

			// Act
			got := PoolValues(newest, testCase.subnetID, testCase.statistic)

			// Assert
			if !maps.Equal(got, testCase.want) {
				t.Errorf("subnet %d's pools have %s %v by pool-id, want %v", testCase.subnetID, testCase.statistic, got, testCase.want)
			}
		})
	}
}

func TestCapacityMultiplesSayHowManyTimesASubnetsPoolsCountItsCapacity(t *testing.T) {
	// Pools that count their subnet's capacity more than once are what Kea
	// leaves after a subnet4-add; the multiple tells those subnets from the
	// ones Kea counts right. A subnet whose pools have no capacity has
	// nothing to compare, so it has no multiple.
	tests := []struct {
		name    string
		capture string
		edit    func(newest map[string]float64)
		want    map[int]float64
	}{
		{
			"after a full reconfiguration", StatisticGetAllPoolsReconfigured321,
			func(map[string]float64) {}, map[int]float64{1: 1, 2: 1, 3: 1, 4: 1, 6: 1},
		},
		{
			"right after a subnet4-add", StatisticGetAllPoolsAfterSubnet4Add321,
			func(map[string]float64) {}, map[int]float64{1: 2, 2: 2, 3: 1},
		},
		{
			"subnet 1's pools without their capacity", StatisticGetAllPoolsReconfigured321,
			func(newest map[string]float64) { delete(newest, PoolKey(1, 0, TotalAddresses)) },
			map[int]float64{2: 1, 3: 1, 4: 1, 6: 1},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			newest := NewestValues(t, testCase.capture)
			testCase.edit(newest)

			// Act
			got := CapacityMultiples(t, newest)

			// Assert
			if !maps.Equal(got, testCase.want) {
				t.Errorf("%s's pools count their subnets' capacity %v times over, by subnet ID; want %v", testCase.capture, got, testCase.want)
			}
		})
	}
}

func TestCapacityMultiplesFailOnPoolsOfASubnetWithoutItsCapacity(t *testing.T) {
	// Pools with capacity in a subnet with none, or none Kea reports, cannot
	// be compared with it; a multiple of them would divide by 0 and compare
	// as no multiple at all. The capture as Kea sent it is the case that
	// must not fail.
	tests := []struct {
		name         string
		edit         func(newest map[string]float64)
		wantFailures int
	}{
		{"the capture as Kea sent it", func(map[string]float64) {}, 0},
		{"subnet 1 without its total-addresses", func(newest map[string]float64) { delete(newest, SubnetKey(1, TotalAddresses)) }, 1},
		{"subnet 1 with a total-addresses of 0", func(newest map[string]float64) { newest[SubnetKey(1, TotalAddresses)] = 0 }, 1},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			newest := NewestValues(t, StatisticGetAllPoolsReconfigured321)
			testCase.edit(newest)
			recording := &tbtest.Recording{TB: t}

			// Act
			CapacityMultiples(recording, newest)

			// Assert
			if len(recording.Failures) != testCase.wantFailures {
				t.Errorf("CapacityMultiples failed %d times (%q), want %d", len(recording.Failures), recording.Failures, testCase.wantFailures)
			}
		})
	}
}
