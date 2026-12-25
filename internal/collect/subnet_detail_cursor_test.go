package collect

import (
	"reflect"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for subnet_detail_cursor.go: how far a read of every listed subnet's
// detail has got, and what it has found, from the captured replies.

// listedCaptured returns the subnets the captured subnet4-list lists.
func listedCaptured(t *testing.T) []subnetIdentity {
	t.Helper()
	listed, err := decodeSubnetList(keatest.Arguments(t, keatest.Subnet4List321))
	if err != nil {
		t.Fatalf("decode the captured subnet4-list: %v", err)
	}
	return listed
}

// detailCaptured returns what the subnet4-get reply captured as capture says
// of its subnet.
func detailCaptured(t *testing.T, capture string) subnetDetail {
	t.Helper()
	detail, err := readSubnetDetail(keatest.Arguments(t, capture))
	if err != nil {
		t.Fatalf("read the captured %s: %v", capture, err)
	}
	return detail
}

func TestTheDetailCursorWalksTheListedSubnetsInOrder(t *testing.T) {
	// subnet4-get is asked for each listed subnet once, in the order listed;
	// a subnet skipped or asked for twice would leave its user-context out
	// or spend a call of a read that may span rounds for nothing.

	// Arrange
	cursor := newSubnetDetailCursor(capturedConfigHash, listedCaptured(t))
	gone := detailCaptured(t, keatest.Subnet4GetMissing321)
	var ids []uint32

	// Act
	id, ok := cursor.next()
	for ; ok; id, ok = cursor.next() {
		ids = append(ids, id)
		cursor.advance(gone)
	}

	// Assert
	if want := []uint32{1, 2, 3, 4}; !slices.Equal(ids, want) {
		t.Errorf("the cursor gave the IDs %v, want %v", ids, want)
	}
}

func TestTheDetailCursorKeepsEachFoundSubnetsContextAndLeavesOutAGoneOne(t *testing.T) {
	// Each subnet keeps the network subnet4-list gave it and takes the
	// user-context subnet4-get gives; a subnet Kea no longer has is a
	// configuration change, left out rather than exported with no
	// context, and the read is of the configuration it began on.

	// Arrange
	cursor := newSubnetDetailCursor(capturedConfigHash, listedCaptured(t))
	details := []subnetDetail{
		detailCaptured(t, keatest.Subnet4Get321),
		detailCaptured(t, keatest.Subnet4GetMissing321),
		detailCaptured(t, keatest.Subnet4GetInNetwork321),
		detailCaptured(t, keatest.Subnet4GetNoContext321),
	}

	// Act
	for _, detail := range details {
		cursor.advance(detail)
	}
	read := cursor.result()

	// Assert
	if read.state != subnetReadDone || read.hash != capturedConfigHash {
		t.Fatalf("result = state %v, hash %q; want done, %q", read.state, read.hash, capturedConfigHash)
	}
	want := []subnetView{detailedSubnets[0], detailedSubnets[2], detailedSubnets[3]}
	if views := viewsOf(t, read.subnets); !reflect.DeepEqual(views, want) {
		t.Errorf("result holds %+v, want %+v", views, want)
	}
}

func TestTheDetailCursorIsPendingUntilTheLastListedSubnetIsRead(t *testing.T) {
	// A read cut short goes on in a later round; reported done before its
	// last subnet, it would export the identity of only some subnets as if
	// it were every subnet's.

	// Arrange
	cursor := newSubnetDetailCursor(capturedConfigHash, listedCaptured(t))
	gone := detailCaptured(t, keatest.Subnet4GetMissing321)
	for range 3 {
		cursor.advance(gone)
	}

	// Act
	beforeLast := cursor.result()
	cursor.advance(gone)
	afterLast := cursor.result()

	// Assert
	if beforeLast.state != subnetReadPending || afterLast.state != subnetReadDone {
		t.Errorf("result before the last subnet is %v, after it %v; want pending, done", beforeLast.state, afterLast.state)
	}
}

func TestADetailCursorOfNoListedSubnetsIsDoneAtOnce(t *testing.T) {
	// A Kea with no subnets lists none; its read is done with no call, or
	// a read with nothing to ask would stay pending in every round.

	// Arrange
	cursor := newSubnetDetailCursor(capturedConfigHash, nil)

	// Act
	_, more := cursor.next()
	read := cursor.result()

	// Assert
	if more || read.state != subnetReadDone || read.hash != capturedConfigHash || len(read.subnets) != 0 {
		t.Errorf("a cursor of no subnets gives a next subnet: %v, result state %v, hash %q, subnets %v; want false, done, %q, none",
			more, read.state, read.hash, read.subnets, capturedConfigHash)
	}
}
