package collect

import (
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for lease_page.go: asking for a lease page, and what its reply says
// about paging.

func TestARequestAsksForItsPageFromWhereItStarts(t *testing.T) {
	// The first page is asked for from "start", any other after the address
	// it follows, each with the request's limit.
	tests := []struct {
		name    string
		request leasePageRequest
		want    string
	}{
		{"the first page", leasePageRequest{limit: 1000}, `{"from":"start","limit":1000}`},
		{"a later page", leasePageRequest{after: netip.MustParseAddr("192.0.2.12"), limit: 1000}, `{"from":"192.0.2.12","limit":1000}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			request := testCase.request

			// Act
			arguments := request.arguments()

			// Assert
			if string(arguments) != testCase.want {
				t.Errorf("arguments = %s, want %s", arguments, testCase.want)
			}
		})
	}
}

func TestEveryLeaseMovesTheCursorButOnlyCachedOnesAreKept(t *testing.T) {
	// The next page starts after the page's last address, whether or not its
	// lease is cached, so a page of leases that are not does not read again.
	// A page as long as the limit may have more after it; a shorter one is
	// the last. The page remembers where it started.
	tests := []struct {
		name       string
		capture    string
		after      string
		wantLeases []string
		wantCursor string
		wantLast   bool
	}{
		{"a full page", capturedLeasePage, "", []string{"192.0.2.10"}, "192.0.2.12", false},
		{"the last page", capturedLastLeasePage, "192.0.2.12", nil, "192.0.2.14", true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			request := leasePageRequest{after: addressOf(t, testCase.after), limit: capturedLeasePageLimit}
			arguments := keatest.Arguments(t, testCase.capture)

			// Act
			page, err := request.decode(arguments)

			// Assert
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			kept := addresses(page.leases)
			if !slices.Equal(kept, testCase.wantLeases) || page.cursor.String() != testCase.wantCursor ||
				page.last != testCase.wantLast || page.after != request.after {
				t.Errorf("kept %v, cursor %s, last %v, after %s; want %v, %s, %v, %s",
					kept, page.cursor, page.last, page.after,
					testCase.wantLeases, testCase.wantCursor, testCase.wantLast, request.after)
			}
		})
	}
}

func TestThePageAfterTheLastLeaseIsEmptyAndLast(t *testing.T) {
	// Kea answers the page after the last lease with result 3 and no lease:
	// nothing to cache, no cursor, and no page after it.

	// Arrange
	request := leasePageRequest{after: netip.MustParseAddr("192.0.2.14"), limit: capturedLeasePageLimit}
	arguments := keatest.Arguments(t, capturedEmptyLeasePage)

	// Act
	page, err := request.decode(arguments)

	// Assert
	if err != nil || len(page.leases) != 0 || page.cursor.IsValid() || !page.last {
		t.Errorf("decode = %+v, %v; want no lease, no cursor, the last page", page, err)
	}
}

func TestAPageThatCannotBeReadIsRefused(t *testing.T) {
	// A page is merged as the range from its start to its last address, so
	// a lease with no IPv4 address, or addresses that do not ascend from the
	// page's start, would put the cache out of order; such a page is refused
	// rather than merged. So is a lease whose MAC or client identifier is not
	// written as Kea writes them, since its load-balancing peer is hashed
	// from their octets.
	tests := []struct {
		name      string
		after     string
		arguments func(t *testing.T) json.RawMessage
		want      error
	}{
		{"arguments that are not an object", "", func(*testing.T) json.RawMessage { return json.RawMessage(`[1]`) }, nil},
		{"a lease without an address", "", func(t *testing.T) json.RawMessage {
			return keatest.DerivedArguments(t, capturedLeasePage, func(arguments map[string]any) {
				delete(pageLeases(arguments)[1].(map[string]any), "ip-address")
			})
		}, errLeaseWithoutAddress},
		{"an IPv6 address", "", func(t *testing.T) json.RawMessage {
			return keatest.DerivedArguments(t, capturedLeasePage, func(arguments map[string]any) {
				pageLeases(arguments)[1].(map[string]any)["ip-address"] = "2001:db8::1"
			})
		}, errLeaseWithoutAddress},
		{"a MAC not in colon-separated hex", "", func(t *testing.T) json.RawMessage {
			return keatest.DerivedArguments(t, capturedLeasePage, func(arguments map[string]any) {
				pageLeases(arguments)[1].(map[string]any)["hw-address"] = "02-00-00-00-00-11"
			})
		}, errNotColonHex},
		{"a client identifier not in colon-separated hex", "", func(t *testing.T) json.RawMessage {
			return keatest.DerivedArguments(t, capturedLeasePage, func(arguments map[string]any) {
				pageLeases(arguments)[0].(map[string]any)["client-id"] = "client-a"
			})
		}, errNotColonHex},
		{"addresses out of order", "", func(t *testing.T) json.RawMessage {
			return keatest.DerivedArguments(t, capturedLeasePage, func(arguments map[string]any) {
				leases := pageLeases(arguments)
				leases[0], leases[1] = leases[1], leases[0]
			})
		}, errLeasesOutOfOrder},
		{"an address twice", "", func(t *testing.T) json.RawMessage {
			return keatest.DerivedArguments(t, capturedLeasePage, func(arguments map[string]any) {
				pageLeases(arguments)[1].(map[string]any)["ip-address"] = "192.0.2.10"
			})
		}, errLeasesOutOfOrder},
		{"a page that starts at its start", "192.0.2.10", func(t *testing.T) json.RawMessage {
			return keatest.Arguments(t, capturedLeasePage)
		}, errLeasesOutOfOrder},
		{"a page that starts before its start", "192.0.2.11", func(t *testing.T) json.RawMessage {
			return keatest.Arguments(t, capturedLeasePage)
		}, errLeasesOutOfOrder},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			request := leasePageRequest{after: addressOf(t, testCase.after), limit: capturedLeasePageLimit}
			arguments := testCase.arguments(t)

			// Act
			_, err := request.decode(arguments)

			// Assert
			if err == nil || (testCase.want != nil && !errors.Is(err, testCase.want)) {
				t.Errorf("decode = %v, want an error matching %v", err, testCase.want)
			}
		})
	}
}
