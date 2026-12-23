package collect

import (
	"encoding/json"
	"maps"
	"math"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
)

// Tests for lease.go: which of Kea's leases are cached, and as what series.

// capturedLeases returns the leases of a lease4-get-page reply's arguments,
// as keaLeases.
func capturedLeases(t *testing.T, arguments json.RawMessage) []keaLease {
	t.Helper()
	var reply leasePageReply
	if err := json.Unmarshal(arguments, &reply); err != nil {
		t.Fatalf("decode the leases: %v", err)
	}
	return reply.Leases
}

func TestALeaseIsCachedWithItsExpiryAndWhatIdentifiesIt(t *testing.T) {
	// A lease in the default state becomes one series: its expiry, cltt plus
	// valid-lft, labelled by its address, MAC, client identifier, hostname
	// and subnet ID.

	// Arrange
	lease := capturedLeases(t, keatest.Arguments(t, capturedLeasePage))[0]

	// Act
	cached, ok := lease.cached()

	// Assert
	if !ok {
		t.Fatalf("the lease in the default state was not cached")
	}
	metric := promtest.Written(t, cached.metric)
	want := map[string]string{
		"ip": "192.0.2.10", "mac": "02:00:00:00:00:10", "client_id": "01:02:00:00:00:00:10",
		"hostname": "compat-a.example", "subnet": "1",
	}
	if labels := promtest.Labels(metric); !maps.Equal(labels, want) || cached.address.String() != "192.0.2.10" {
		t.Errorf("cached at %s with labels %v, want 192.0.2.10 and %v", cached.address, labels, want)
	}
	if value := promtest.SampleValue(metric); value != 1797952212+7200 {
		t.Errorf("value = %v, want cltt plus valid-lft, %v", value, 1797952212+7200)
	}
}

func TestACachedLeaseKeepsThePeerItsClientIdentifierHashesTo(t *testing.T) {
	// The captured lease's client identifier hashes to 209 and its MAC to
	// 134, as Kea 3.2.1's own hash prints them: the secondary's by the one,
	// the primary's by the other. Kea hashes the client identifier.

	// Arrange
	lease := capturedLeases(t, keatest.Arguments(t, capturedLeasePage))[0]

	// Act
	cached, _ := lease.cached()

	// Assert
	if cached.peer != secondaryOwner {
		t.Errorf("peer = %d, want %d, the secondary, by the client identifier", cached.peer, secondaryOwner)
	}
}

func TestOnlyALeaseInTheDefaultStateIsCached(t *testing.T) {
	// Declined, reclaimed, released and registered leases are not in use,
	// so none is exported.

	// Arrange
	leases := append(capturedLeases(t, keatest.Arguments(t, capturedLeasePage)),
		capturedLeases(t, keatest.Arguments(t, capturedLastLeasePage))...)
	var cachedStates, droppedStates []int

	// Act
	for _, lease := range leases {
		if _, ok := lease.cached(); ok {
			cachedStates = append(cachedStates, lease.State)
		} else {
			droppedStates = append(droppedStates, lease.State)
		}
	}

	// Assert
	if !slices.Equal(cachedStates, []int{0}) || !slices.Equal(droppedStates, []int{1, 2, 3, 4}) {
		t.Errorf("cached states %v and dropped %v, want 0 cached and 1 to 4 dropped", cachedStates, droppedStates)
	}
}

func TestALeaseThatNeverExpiresExpiresAtInfinity(t *testing.T) {
	// Kea gives a lease that never expires the largest valid-lft, which is no
	// time to add to cltt.

	// Arrange
	lease := capturedLeases(t, keatest.Arguments(t, capturedLeasePage))[0]
	lease.ValidLft = infiniteLifetime

	// Act
	cached, _ := lease.cached()

	// Assert
	if value := promtest.Value(t, cached.metric); !math.IsInf(value, 1) {
		t.Errorf("value = %v, want +Inf", value)
	}
}
