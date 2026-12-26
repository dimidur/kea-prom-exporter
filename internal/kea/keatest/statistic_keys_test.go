package keatest

import "testing"

// Tests for statistic_keys.go: Kea's names for a subnet's and a pool's
// statistics, written and read back.

func TestStatisticKeysAreWrittenAsKeaNamesThem(t *testing.T) {
	// A test that looks a statistic up by a key Kea does not write finds
	// nothing, and a test that expects nothing then passes; the keys are the
	// ones Kea 3.2.1 writes in the captures.
	tests := []struct {
		name  string
		write func() string
		want  string
	}{
		{"a subnet's statistic", func() string { return SubnetKey(3, TotalAddresses) }, "subnet[3].total-addresses"},
		{"a pool's statistic", func() string { return PoolKey(2, 9, AssignedAddresses) }, "subnet[2].pool[9].assigned-addresses"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange: the key testCase writes.

			// Act
			got := testCase.write()

			// Assert
			if got != testCase.want {
				t.Errorf("the key is %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestOnlyAStatisticOfASubnetsPoolsIsReadAsOne(t *testing.T) {
	// The readers take a key apart only when it is one Kea writes for a
	// subnet, and then for a pool of it; a server-wide or malformed key read
	// as a subnet's would put another statistic's value in a subnet.
	tests := []struct {
		name       string
		key        string
		wantSubnet bool
		wantPool   bool
	}{
		{"a pool's statistic", "subnet[2].pool[9].assigned-addresses", true, true},
		{"a subnet's own statistic", "subnet[3].total-addresses", true, false},
		{"a server-wide statistic", "total-addresses", false, false},
		{"a subnet ID that is not a number", "subnet[x].total-addresses", false, false},
		{"a subnet with no statistic named", "subnet[3]", false, false},
		{"a pool with no statistic named", "subnet[2].pool[9]", true, false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange: the key testCase names.

			// Act
			_, rest, isSubnet := readSubnetKey(testCase.key)
			_, _, isPool := readPoolKey(rest)

			// Assert
			if isSubnet != testCase.wantSubnet || isPool != testCase.wantPool {
				t.Errorf("%q is read as a subnet's %v, a pool's %v; want %v, %v",
					testCase.key, isSubnet, isPool, testCase.wantSubnet, testCase.wantPool)
			}
		})
	}
}

func TestAPoolKeyIsReadBackToTheSubnetPoolAndStatisticItWasWrittenFor(t *testing.T) {
	// The readers undo what PoolKey writes, so a test can say which subnet,
	// pool-id and statistic each value of a capture belongs to.

	// Arrange
	key := PoolKey(2, 9, AssignedAddresses)

	// Act
	subnetID, rest, isSubnet := readSubnetKey(key)
	poolID, name, isPool := readPoolKey(rest)

	// Assert
	if !isSubnet || !isPool || subnetID != 2 || poolID != 9 || name != AssignedAddresses {
		t.Errorf("%q is read as subnet %d (%v), pool-id %d (%v), %q; want subnet 2, pool-id 9, %q",
			key, subnetID, isSubnet, poolID, isPool, name, AssignedAddresses)
	}
}
