//go:build compat

package main

// The compatibility check: the exporter against a running Kea. How to run it
// is in CONTRIBUTING.md, "Tests against a real Kea"; why it exists and when CI
// runs it is in docs/explanation/project.md, "Compatibility is checked against
// a real Kea". The Kea under test is the one startKea starts.

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	dto "github.com/prometheus/client_model/go"
)

// withoutOwnMetrics is contract without the families the exporter reports
// about itself beside each round, which a round of Kea does not yield.
func withoutOwnMetrics(t *testing.T, contract map[string]family) map[string]family {
	t.Helper()
	kept := maps.Clone(contract)
	for _, name := range promtest.DescribedNames(t, buildInfoGauge(testBuild)) {
		delete(kept, name)
	}
	return kept
}

// leasePageSize is the limit each lease4-get-page asks for, the exporter's
// as the test's own. It is under the number of leases Kea holds and does not
// divide it, so reading them fills pages, leaves a short one, and ends on an
// empty one.
const leasePageSize = collect.MinLeasePageSize

// leaseRefreshInterval is how long the exporter spreads a read of Kea's whole
// lease table across.
const leaseRefreshInterval = time.Minute

// leasePage is the arguments of a lease4-get-page reply, each lease read for
// its address alone.
type leasePage struct {
	Leases []struct {
		Address string `json:"ip-address"`
	} `json:"leases"`
	Count int `json:"count"`
}

// readLeasePages reads Kea's leases through client, leasePageSize at a time,
// each page after the last address of the one before, and returns the pages
// up to the first that holds no lease. With Kea holding held leases, it
// reads at most two pages more than they fill, so a Kea that ignores where a
// page starts cannot keep it reading.
func readLeasePages(t *testing.T, client *kea.Client, held int) []leasePage {
	t.Helper()
	var pages []leasePage
	from := "start"
	for range held/leasePageSize + 3 {
		page := readLeasePage(t, client, from)
		pages = append(pages, page)
		if len(page.Leases) == 0 {
			break
		}
		from = page.Leases[len(page.Leases)-1].Address
	}
	return pages
}

// readLeasePage asks Kea, through client, for the page of up to leasePageSize
// leases that follows the address from, or the first page when from is
// "start", and returns the page Kea answers with.
func readLeasePage(t *testing.T, client *kea.Client, from string) leasePage {
	t.Helper()
	reply, err := callKeaErr(t, client, "lease4-get-page", map[string]any{"from": from, "limit": leasePageSize})
	if err != nil {
		t.Fatalf("read the lease page after %s: %v", from, err)
	}
	return decodeInto[leasePage](t, "lease4-get-page", reply)
}

// firstDifference returns where got and want first differ: the index and
// each one's address there, "" past its end.
func firstDifference(got, want []string) string {
	for i := range max(len(got), len(want)) {
		var gotAt, wantAt string
		if i < len(got) {
			gotAt = got[i]
		}
		if i < len(want) {
			wantAt = want[i]
		}
		if gotAt != wantAt {
			return fmt.Sprintf("index %d: %q, want %q", i, gotAt, wantAt)
		}
	}
	return "nowhere"
}

// newCompatRound returns the exporter's round, built as the exporter builds
// it from flags, against the Kea that settings reach through transport, with
// the records of every level its logger keeps and the fixed clock it reads.
func newCompatRound(t *testing.T, settings kea.Settings, transport http.RoundTripper, flags ...string) (*collect.RoundRunner, *logtest.Records, *clocktest.Clock) {
	t.Helper()
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	clock := clocktest.At(time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC))
	_, opts := parsedOptions(t, flags...)
	options, err := opts.collectOptions()
	if err != nil {
		t.Fatalf("the flags %q are refused: %v", flags, err)
	}
	return newKeaRoundRunner(settings, options, transport, logger, clock.Now), records, clock
}

// gatherRound gathers one round of runner under the limit a scrape without
// Prometheus's header gets: the exporter's --kea-timeout, which settings
// carry.
func gatherRound(t *testing.T, runner *collect.RoundRunner, settings kea.Settings) []*dto.MetricFamily {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), settings.Timeout)
	defer cancel()
	families, err := runner.Gather(ctx)
	if err != nil {
		t.Fatalf("gather a round of this Kea: %v", err)
	}
	return families
}

func TestARealKeaMeetsWhatTheExporterDependsOn(t *testing.T) {
	// One scrape of the Kea under test, the lease export's second read of
	// the table, the subnet export's identity and the statistics of each
	// subnet's pools included, and one read of its leases a page at a time,
	// held to each property the exporter depends on, or a reader of lease
	// pages would.
	// Each subtest is one property; its name is what a failure reports.
	// Kea's replies to the rounds and to the lease reads are saved to
	// t.ArtifactDir(), formatted as fixtures.

	// Arrange: a first round reads every lease and the subnet identity, then
	// Kea's leases change and a lease refresh interval goes by, so the round
	// under test reads them again; it sends the subnet identity the first
	// round read, or finishes a read of it the first round's deadline cut
	// short.
	settings := startKea(t)
	transport := newRecordingTransport(t.ArtifactDir(), http.DefaultTransport)
	runner, records, clock := newCompatRound(t, settings, transport, "--lease-export=active",
		"--lease-refresh-interval="+leaseRefreshInterval.String(),
		fmt.Sprintf("--lease-page-size=%d", leasePageSize),
		"--subnet-info", contextLabelsFlag, poolStatisticsOn)
	gatherRound(t, runner, settings)
	changeLeases(t, kea.NewClient(settings, nil))
	clock.Advance(leaseRefreshInterval)

	// Act
	families := gatherRound(t, runner, settings)
	pages := readLeasePages(t, kea.NewClient(settings, transport), len(changedAddresses(t, false)))

	// Assert: each property in a subtest of its own, which reads it from
	// the round or the pages above.
	t.Run("kea_up", func(t *testing.T) {
		// A command that fails against this Kea is one the exporter cannot
		// rely on, and every other property is then read from a round that
		// lacks its metrics.

		// Arrange: the parent's round.

		// Act
		up := promtest.SumOf(families, "kea_up")

		// Assert
		if up != 1 {
			t.Errorf("kea_up = %v, want 1: a control command failed against this Kea", up)
		}
	})
	t.Run("metric_set", func(t *testing.T) {
		// The families a real Kea yields are the contract's: one missing or
		// unexpected here breaks dashboards on that Kea while the unit tests,
		// against captures, still pass. Kea under test has no HA hook, so
		// without the families of relationships; the round exports two
		// user-context keys, so subnet identity carries a label for each.

		// Arrange
		want := withoutOwnMetrics(t, withoutRelationshipMetrics(metricContract))
		want["kea_dhcp4_subnet_info"] = gauge("context_comment", "context_site", "prefix", "shared_network", "subnet")

		// Act: the families are the parent's round.

		// Assert
		assertExportsExactly(t, families, want)
	})
	t.Run("drop_reasons_sum_to_the_total", func(t *testing.T) {
		// The per-reason drop counters are a breakdown of the total; a reason
		// Kea counts that the exporter does not would leave them short of it.

		// Arrange: the parent's round, whose Kea was sent a malformed packet.

		// Act
		total := promtest.SumOf(families, "kea_dhcp4_packets_dropped_total")
		reasons := promtest.SumOf(families, "kea_dhcp4_packets_dropped_by_reason_total")

		// Assert
		if total == 0 {
			t.Fatal("Kea reports no dropped packets, so this property was not exercised; did the malformed packet reach it?")
		}
		if reasons != total {
			t.Errorf("drop reasons sum to %v but the total is %v", reasons, total)
		}
	})
	t.Run("every_statistic_is_known", func(t *testing.T) {
		// A statistic this Kea reports that the exporter neither exports nor
		// lists as unmapped is one a Kea release added, and is missing from
		// the export until it is mapped.

		// Arrange: the parent's round and what it logged.

		// Act
		up := promtest.SumOf(families, "kea_up")
		unhandled := collecttest.LoggedUnhandledStatistics(records)
		var unknown []string
		for _, key := range unhandled {
			if !slices.Contains(collecttest.UnmappedStatistics, collecttest.MaskIndexes(key)) {
				unknown = append(unknown, key)
			}
		}
		slices.Sort(unknown)

		// Assert
		if up != 1 {
			t.Fatal("a control command failed, so Kea's statistics may not have been read; this property was not exercised")
		}
		if len(unknown) > 0 {
			t.Errorf("statistics the exporter cannot export and does not list in collecttest.UnmappedStatistics: %v", unknown)
		}
		// The check above reads the log, so it would pass with nothing logged.
		// The gauge counts the same statistics; agreeing with it shows the log
		// missed none.
		if got := promtest.SumOf(families, "kea_exporter_unhandled_statistics"); got != float64(len(unhandled)) {
			t.Errorf("kea_exporter_unhandled_statistics = %v, but %d statistics were logged as unhandled", got, len(unhandled))
		}
	})
	t.Run("lease_page_holds_at_most_the_limit_and_counts_it", func(t *testing.T) {
		// The lease export asks for a page of at most its limit and reads
		// the count as the number of leases in it; a page over the limit or
		// miscounted would make it stop early or read past the table.

		// Arrange: the parent's pages.

		// Act: each page as read.

		// Assert
		for i, page := range pages {
			if page.Count != len(page.Leases) || page.Count > leasePageSize {
				t.Errorf("page %d counts %d leases and holds %d, want a count of its leases, at most %d",
					i, page.Count, len(page.Leases), leasePageSize)
			}
		}
	})
	t.Run("lease_pages_are_full_until_the_last", func(t *testing.T) {
		// Every page before the last with leases holds as many as were
		// asked for, so a short page is the last with leases.

		// Arrange: the parent's pages.

		// Act
		beforeTheLast := pages[:max(len(pages)-2, 0)]

		// Assert
		for i, page := range beforeTheLast {
			if page.Count != leasePageSize {
				t.Errorf("page %d holds %d leases before the last page with leases, want a full page of %d",
					i, page.Count, leasePageSize)
			}
		}
	})
	t.Run("lease_pages_end_on_an_empty_page_after_more_than_one", func(t *testing.T) {
		// The lease export takes an empty page as the end of the table; a
		// table read in one page would not show that Kea pages at all.

		// Arrange: the parent's pages.

		// Act: the pages as read.

		// Assert
		if len(pages) < 3 {
			t.Errorf("read %d pages, want at least two with leases and an empty one after them", len(pages))
		}
		if last := pages[len(pages)-1]; len(last.Leases) != 0 {
			t.Errorf("the last page read holds %d leases, want the reading to end on an empty page", len(last.Leases))
		}
	})
	t.Run("lease_pages_hold_every_lease_once_in_address_order", func(t *testing.T) {
		// Each page starts after the last address of the one before, and the
		// leases come back in ascending address order although they were
		// added in another.

		// Arrange
		want := changedAddresses(t, false)

		// Act
		var read []string
		for _, page := range pages {
			for _, lease := range page.Leases {
				read = append(read, lease.Address)
			}
		}

		// Assert
		if !slices.Equal(read, want) {
			t.Errorf("the pages hold %d leases, want the %d Kea holds, in address order", len(read), len(want))
		}
	})
	t.Run("lease_export_is_every_lease_in_use", func(t *testing.T) {
		// The second read replaced what the first read: the export is every
		// lease Kea holds in use now, the deleted ones gone and the added
		// ones there, and none in another state. The export is the active
		// one, which on this Kea, without the HA hook, is every lease: its
		// status-get reply is read as no relationship.

		// Arrange
		want := changedAddresses(t, true)

		// Act
		exported := promtest.LabelValues(families, "kea_dhcp4_lease_expiry_time_seconds", "ip")
		slices.SortFunc(exported, func(left, right string) int {
			return netip.MustParseAddr(left).Compare(netip.MustParseAddr(right))
		})

		// Assert
		if !slices.Equal(exported, want) {
			t.Errorf("exported %d leases, want the %d in use Kea holds now; first differing at %v",
				len(exported), len(want), firstDifference(exported, want))
		}
	})
	t.Run("subnet_info_is_every_subnet_with_its_identity_and_context", func(t *testing.T) {
		// One series per configured subnet, its shared network, and each
		// label's value from the subnet's own user-context, a comment
		// included, empty for a key the subnet lacks though its shared
		// network has it. A reply this Kea shapes otherwise would leave
		// dashboards joined on these labels with wrong or missing subnets
		// while the unit tests, against captures, still pass.

		// Arrange
		want := subnetInfoWithContext

		// Act: the families are the parent's round.

		// Assert
		assertSubnetInfo(t, families, want)
	})
	t.Run("subnet_identity_is_read_with_the_subnet_commands", func(t *testing.T) {
		// On a Kea with the hook the export must read identity with
		// subnet4-list and subnet4-get, not with config-get, which carries
		// Kea's secrets. Both give the same labels, so only the way logged
		// shows which was read.

		// Arrange
		want := []string{"subnet4-list and subnet4-get"}

		// Act
		sources := records.Values("reading subnet identity", "source")

		// Assert
		if !slices.Equal(sources, want) {
			t.Errorf("subnet identity was logged as read from %q, want only from %q", sources, want)
		}
	})
	t.Run("every_status_field_is_known", func(t *testing.T) {
		// Every status-get field the exporter reads has the shape it expects
		// on this Kea, and every state it reports is one the exporter knows.

		// Arrange: the parent's round and what it logged.

		// Act
		up := promtest.SumOf(families, "kea_up")
		unhandled := promtest.SumOf(families, "kea_exporter_unhandled_status_fields")

		// Assert
		if up != 1 {
			t.Fatal("a control command failed, so Kea's status may not have been read; this property was not exercised")
		}
		if unhandled != 0 {
			fields := collecttest.LoggedUnhandledStatusFields(records)
			t.Errorf("kea_exporter_unhandled_status_fields = %v; logged as unhandled: %v", unhandled, fields)
		}
	})
}
