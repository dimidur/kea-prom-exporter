package collect

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/prometheus/client_golang/prometheus"
)

// Fixtures the lease tests share: the captured lease pages, cached leases by
// address, and a Kea that pages through leases as lease4-get-page does.

// The captured lease pages, and capturedLeasePageLimit, the leases a page
// they asked for.
const (
	capturedLeasePage      = keatest.Lease4GetPage321
	capturedLastLeasePage  = keatest.Lease4GetPageLast321
	capturedEmptyLeasePage = keatest.Lease4GetPageEmpty321
	capturedLeasePageLimit = 3
)

// firstPageRequest is the request the captured first page answers.
var firstPageRequest = leasePageRequest{limit: capturedLeasePageLimit}

// activeOptions are leaseOptions(interval) with the active export.
func activeOptions(interval time.Duration) Options {
	options := leaseOptions(interval)
	options.Leases.Export = leaseExportActive
	return options
}

// pageLeases returns the leases of a page's arguments, for an edit.
func pageLeases(arguments map[string]any) []any { return arguments["leases"].([]any) }

// addressOf returns address parsed, or the address that is not valid when it
// is empty.
func addressOf(t testing.TB, address string) netip.Addr {
	t.Helper()
	if address == "" {
		return netip.Addr{}
	}
	parsed, err := netip.ParseAddr(address)
	if err != nil {
		t.Fatalf("parse %q: %v", address, err)
	}
	return parsed
}

// leaseAt returns a cachedLease at address with no series, for a test that
// reads only addresses.
func leaseAt(t testing.TB, address string) cachedLease {
	t.Helper()
	return cachedLease{address: addressOf(t, address)}
}

// leasesAt returns cachedLeases at addresses, in their order, with no series.
func leasesAt(t testing.TB, addresses ...string) []cachedLease {
	t.Helper()
	leases := make([]cachedLease, 0, len(addresses))
	for _, address := range addresses {
		leases = append(leases, leaseAt(t, address))
	}
	return leases
}

// addresses returns the addresses of leases, in their order.
func addresses(leases []cachedLease) []string {
	var listed []string
	for _, lease := range leases {
		listed = append(listed, lease.address.String())
	}
	return listed
}

// cachedAddresses returns the addresses table caches, in their order.
func cachedAddresses(table *leaseTable) []string {
	snapshot, _ := table.load()
	return addresses(snapshot.leases)
}

// tableCollector is a prometheus.Collector of a leaseTable: it describes the
// lease families and collects what the table emits.
type tableCollector struct{ table *leaseTable }

// Describe sends the lease families.
func (c tableCollector) Describe(out chan<- *prometheus.Desc) {
	out <- leaseExpiry
	out <- leaseTableReadTime
}

// Collect emits every lease of the table.
func (c tableCollector) Collect(out chan<- prometheus.Metric) { c.table.emit(out, everyLease()) }

// twoLeasePage returns the captured first page with its second lease, which
// Kea declined, in the default state too, so the page caches two leases.
func twoLeasePage(t testing.TB) leasePage {
	t.Helper()
	arguments := keatest.DerivedArguments(t, capturedLeasePage, func(arguments map[string]any) {
		pageLeases(arguments)[1].(map[string]any)["state"] = json.Number("0")
	})
	page, err := firstPageRequest.decode(arguments)
	if err != nil || len(page.leases) != 2 {
		t.Fatalf("decode the derived page: %d leases, %v; want 2", len(page.leases), err)
	}
	return page
}

// pagingKea is a Caller that answers lease4-get-page from its leases, a page
// of those after "from" at a time in address order, as Kea's backends do,
// and every other command as its Kea does. Its Kea records every call,
// lease4-get-page's included, and a lease4-get-page error set in its Kea's
// Errs fails that command. Safe for concurrent use.
type pagingKea struct {
	*collecttest.Kea

	mu     sync.Mutex
	leases []map[string]any
}

// newPagingKea returns the pagingKea that answers statistic-get-all and
// status-get as a healthy Kea does, and pages through leases at addresses,
// each the captured cached lease with its own address and MAC.
func newPagingKea(t testing.TB, addresses ...string) *pagingKea {
	t.Helper()
	healthy := collecttest.HealthyKea(t)
	healthy.Replies[cmdLease4GetPage] = json.RawMessage(`{}`)
	kea := &pagingKea{Kea: healthy}
	kea.set(t, addresses...)
	return kea
}

// set replaces the leases the Kea holds with those at addresses.
func (k *pagingKea) set(t testing.TB, addresses ...string) {
	t.Helper()
	var captured map[string]any
	if err := json.Unmarshal(keatest.Arguments(t, capturedLeasePage), &captured); err != nil {
		t.Fatalf("decode %s: %v", capturedLeasePage, err)
	}
	template := pageLeases(captured)[0].(map[string]any)
	leases := make([]map[string]any, 0, len(addresses))
	for i, address := range addresses {
		lease := maps.Clone(template)
		lease["ip-address"] = address
		lease["hw-address"] = fmt.Sprintf("02:00:00:00:01:%02x", i)
		leases = append(leases, lease)
	}
	slices.SortFunc(leases, func(left, right map[string]any) int {
		return addressOf(t, left["ip-address"].(string)).Compare(addressOf(t, right["ip-address"].(string)))
	})
	k.mu.Lock()
	k.leases = leases
	k.mu.Unlock()
}

// Call answers lease4-get-page with the page its arguments ask for, once its
// Kea has recorded the call and not failed it, and any other command as its
// Kea does.
func (k *pagingKea) Call(ctx context.Context, command string, arguments json.RawMessage) (json.RawMessage, error) {
	reply, err := k.Kea.Call(ctx, command, arguments)
	if err != nil || command != cmdLease4GetPage {
		return reply, err
	}
	var query leasePageQuery
	if err := json.Unmarshal(arguments, &query); err != nil {
		return nil, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	page := []map[string]any{}
	for _, lease := range k.leases {
		if len(page) == int(query.Limit) {
			break
		}
		address, _ := netip.ParseAddr(lease["ip-address"].(string))
		if from, err := netip.ParseAddr(query.From); query.From == "start" || (err == nil && address.Compare(from) > 0) {
			page = append(page, lease)
		}
	}
	return json.Marshal(map[string]any{"leases": page, "count": len(page)})
}
