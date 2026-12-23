package collect

import (
	"slices"
	"testing"
)

// Tests for load_balance.go: which load-balancing peer Kea's HA hook places
// a lease with.

func TestTheLoadBalanceHashIsKeas(t *testing.T) {
	// Each peer exports the leases Kea's HA hook places with it, so the hash
	// must be Kea's, byte for byte. The hashes were printed by Kea 3.2.1's
	// own QueryFilter::loadBalanceHash and mixing table, compiled on their
	// own: one octet each side of the table, a MAC, client identifiers built
	// from a MAC and from a DUID, and a key longer than any MAC.
	tests := []struct {
		name string
		key  []byte
		want uint8
	}{
		{"octet 00", []byte{0x00}, 175},
		{"octet ff", []byte{0xff}, 234},
		{"a MAC", []byte{0x08, 0x00, 0x27, 0x58, 0xf1, 0xe8}, 47},
		{"a MAC ending in 00", []byte{0x02, 0, 0, 0, 0x01, 0x00}, 92},
		{"the MAC after it", []byte{0x02, 0, 0, 0, 0x01, 0x01}, 141},
		{"a client identifier of type 1 and a MAC", []byte{0x01, 0x08, 0x00, 0x27, 0x58, 0xf1, 0xe8}, 42},
		{"a client identifier holding a DUID", []byte{0xff, 0, 0, 0, 0x01, 0x00, 0x01, 0x00, 0x01, 0x2b, 0xad, 0xbe, 0xef}, 124},
		{"sixteen octets", []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}, 155},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			key := testCase.key

			// Act
			hash := loadBalanceHash(key)

			// Assert
			if hash != testCase.want {
				t.Errorf("loadBalanceHash(% x) = %d, want Kea's %d", key, hash, testCase.want)
			}
		})
	}
}

func TestTheMixingTableHoldsEachByteOnce(t *testing.T) {
	// RFC 3074's mixing table is the numbers 0 to 255 in a pseudo-random
	// order; a number typed twice would leave another out and send some keys
	// to the wrong peer.

	// Arrange
	table := loadBalanceTable[:]

	// Act
	sorted := slices.Sorted(slices.Values(table))

	// Assert
	for i, value := range sorted {
		if int(value) != i {
			t.Fatalf("the mixing table sorted holds %d at %d, want each of 0 to 255 once", value, i)
		}
	}
}

func TestALeaseIsPlacedByItsClientIdentifierElseItsMAC(t *testing.T) {
	// Kea's HA hook hashes a lease's client identifier, or its MAC when the
	// lease has none, and places a lease with neither with no peer. The
	// hashes are those Kea printed above: 47 odd, 42 and 92 even.
	mac := colonHex{text: "08:00:27:58:f1:e8", octets: []byte{0x08, 0x00, 0x27, 0x58, 0xf1, 0xe8}}
	clientID := colonHex{text: "01:08:00:27:58:f1:e8", octets: []byte{0x01, 0x08, 0x00, 0x27, 0x58, 0xf1, 0xe8}}
	evenMAC := colonHex{text: "02:00:00:00:01:00", octets: []byte{0x02, 0, 0, 0, 0x01, 0x00}}
	tests := []struct {
		name  string
		lease keaLease
		want  int
	}{
		{"a MAC alone", keaLease{MAC: mac}, secondaryOwner},
		{"a client identifier and a MAC", keaLease{MAC: mac, ClientID: clientID}, primaryOwner},
		{"another MAC alone", keaLease{MAC: evenMAC}, primaryOwner},
		{"neither", keaLease{}, noLoadBalancingPeer},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			lease := testCase.lease

			// Act
			peer := lease.loadBalancingPeer()

			// Assert
			if peer != testCase.want {
				t.Errorf("loadBalancingPeer = %d, want %d", peer, testCase.want)
			}
		})
	}
}
