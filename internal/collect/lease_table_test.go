package collect

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/expfmt"
)

// Tests for lease_table.go: merging a page into the cached leases, and
// emitting them.

// tableTime is the time a test's merges happen at.
var tableTime = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func TestAPageReplacesTheLeasesInTheRangeItCovers(t *testing.T) {
	// A page covers every address after its start up to its cursor, or
	// every one after its start on the last page: within that range the
	// cache holds what the page holds, and outside it nothing changes.
	tests := []struct {
		name   string
		table  []string
		after  string
		page   []string
		cursor string
		last   bool
		want   []string
	}{
		{"the first page into an empty table", nil, "", []string{"192.0.2.1", "192.0.2.2"}, "192.0.2.2", false,
			[]string{"192.0.2.1", "192.0.2.2"}},
		{"a new lease in the range", []string{"192.0.2.1", "192.0.2.3", "192.0.2.9"}, "", []string{"192.0.2.1", "192.0.2.2", "192.0.2.3"}, "192.0.2.3", false,
			[]string{"192.0.2.1", "192.0.2.2", "192.0.2.3", "192.0.2.9"}},
		{"a lease gone from the range", []string{"192.0.2.1", "192.0.2.2", "192.0.2.3", "192.0.2.9"}, "192.0.2.1", []string{"192.0.2.3"}, "192.0.2.3", false,
			[]string{"192.0.2.1", "192.0.2.3", "192.0.2.9"}},
		{"leases kept that the page does not reach", []string{"192.0.2.1", "192.0.2.5", "192.0.2.9"}, "192.0.2.1", []string{"192.0.2.4"}, "192.0.2.6", false,
			[]string{"192.0.2.1", "192.0.2.4", "192.0.2.9"}},
		{"the last page drops the tail", []string{"192.0.2.1", "192.0.2.5", "192.0.2.9"}, "192.0.2.1", []string{"192.0.2.5"}, "192.0.2.5", true,
			[]string{"192.0.2.1", "192.0.2.5"}},
		{"an empty last page drops everything after its start", []string{"192.0.2.1", "192.0.2.5"}, "192.0.2.1", nil, "", true,
			[]string{"192.0.2.1"}},
		{"an empty last page from the start empties the table", []string{"192.0.2.1", "192.0.2.5"}, "", nil, "", true,
			nil},
		{"a cursor whose lease is not cached still bounds the range", []string{"192.0.2.1", "192.0.2.3", "192.0.2.9"}, "", []string{"192.0.2.1"}, "192.0.2.3", false,
			[]string{"192.0.2.1", "192.0.2.9"}},
		{"addresses ordered by number, not text", []string{"192.0.2.9", "192.0.2.255", "192.0.3.0"}, "192.0.2.9", []string{"192.0.2.10"}, "192.0.2.10", false,
			[]string{"192.0.2.9", "192.0.2.10", "192.0.2.255", "192.0.3.0"}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			table := leasesAt(t, testCase.table...)
			before := slices.Clone(table)
			page := leasePage{
				after: addressOf(t, testCase.after), leases: leasesAt(t, testCase.page...),
				cursor: addressOf(t, testCase.cursor), last: testCase.last,
			}

			// Act
			replaced := replaceRange(table, page)

			// Assert
			if got := addresses(replaced); !slices.Equal(got, testCase.want) {
				t.Errorf("replaced = %v, want %v", got, testCase.want)
			}
			if !slices.Equal(table, before) {
				t.Errorf("the table passed in became %v, want it left as %v", addresses(table), addresses(before))
			}
		})
	}
}

func TestATableEmitsNothingBeforeTheFirstMerge(t *testing.T) {
	// Before any page is read, the table caches no lease and has not been
	// read: nothing to export.

	// Arrange
	var table leaseTable

	// Act
	emitted := promtest.CollectAll(tableCollector{&table})

	// Assert
	if _, read := table.load(); len(emitted) != 0 || read {
		t.Errorf("an empty table emitted %d series and reads as read %v, want none and false", len(emitted), read)
	}
}

func TestATableReadEmptyIsToldApartFromOneNeverRead(t *testing.T) {
	// A Kea with no lease gives an empty table that has been read, which
	// stands in for a failed page as a table never read cannot.

	// Arrange
	var table leaseTable

	// Act
	table.merge(leasePage{last: true}, tableTime)

	// Assert
	if snapshot, read := table.load(); !read || len(snapshot.leases) != 0 {
		t.Errorf("load = %+v, %v; want no lease, read", snapshot, read)
	}
}

func TestATableEmitsEachCachedLeasesSeriesOnce(t *testing.T) {
	// Each lease the table caches is sent as its prebuilt series, once.

	// Arrange
	var table leaseTable
	page := twoLeasePage(t)
	table.merge(page, tableTime)

	// Act
	emitted := promtest.CollectAll(tableCollector{&table})

	// Assert
	want := []prometheus.Metric{page.leases[0].metric, page.leases[1].metric}
	if len(emitted) != len(want) || !slices.Contains(emitted, want[0]) || !slices.Contains(emitted, want[1]) {
		t.Errorf("emitted %d series, want each of the page's %d leases' once", len(emitted), len(want))
	}
}

func TestATableEmitsTheLeasesTheSelectionSelectsAndTheReadTimeAlways(t *testing.T) {
	// The active export emits only the leases this server serves, but the
	// table was read whatever it serves, so the read time is emitted even
	// when no lease is.
	tests := []struct {
		name      string
		selection leaseSelection
		wantLease []bool
	}{
		{"the primary's leases", leaseSelection{byPeer: [len(scopeOwningRoles)]bool{primaryOwner: true}}, []bool{true, false}},
		{"no lease", leaseSelection{}, []bool{false, false}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange: the page's two leases placed one with each peer, and
			// the page the last of a read.
			var table leaseTable
			page := twoLeasePage(t)
			page.leases[0].peer, page.leases[1].peer = primaryOwner, secondaryOwner
			page.last = true
			table.merge(page, tableTime)
			out := make(chan prometheus.Metric, 10)

			// Act
			table.emit(out, testCase.selection)
			close(out)

			// Assert
			var emitted []prometheus.Metric
			for metric := range out {
				emitted = append(emitted, metric)
			}
			for i, want := range testCase.wantLease {
				if got := slices.Contains(emitted, page.leases[i].metric); got != want {
					t.Errorf("lease %d emitted %v, want %v", i, got, want)
				}
			}
			if len(emitted) == 0 || emitted[len(emitted)-1].Desc() != leaseTableReadTime {
				t.Errorf("emitted %d series, the last not the read time; want the read time last", len(emitted))
			}
		})
	}
}

func TestTheReadTimeIsWhenTheLastReadEnded(t *testing.T) {
	// When the last read of Kea's whole table ended is sent once one has,
	// and a page of the next read leaves it as it was until that read ends.
	tests := []struct {
		name  string
		pages []leasePage
		want  []float64
	}{
		{"before a read ends", []leasePage{{cursor: addressOf(t, "192.0.2.1")}}, nil},
		{"as a read ends", []leasePage{{cursor: addressOf(t, "192.0.2.1")}, {last: true}}, []float64{float64(tableTime.Add(time.Minute).Unix())}},
		{"during the next read", []leasePage{{last: true}, {cursor: addressOf(t, "192.0.2.1")}}, []float64{float64(tableTime.Unix())}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			var table leaseTable
			for i, page := range testCase.pages {
				table.merge(page, tableTime.Add(time.Duration(i)*time.Minute))
			}

			// Act
			families := promtest.Gather(t, tableCollector{&table})

			// Assert
			var got []float64
			for metric := range promtest.FamilyMetrics(families, "kea_exporter_lease_table_read_time_seconds") {
				got = append(got, promtest.SampleValue(metric))
			}
			if !slices.Equal(got, testCase.want) {
				t.Errorf("read time = %v, want %v", got, testCase.want)
			}
		})
	}
}

func TestAReadThatEndedIsReportedWhateverTheClockRead(t *testing.T) {
	// Whether a read of the table has ended is not judged by the time it
	// ended at: a clock that reads the zero time still reports its read.

	// Arrange
	var table leaseTable
	table.merge(leasePage{last: true}, time.Time{})

	// Act
	families := promtest.Gather(t, tableCollector{&table})

	// Assert
	if size := promtest.FamilySize(families, "kea_exporter_lease_table_read_time_seconds"); size != 1 {
		t.Errorf("a read that ended at the zero time reported %d read times, want 1", size)
	}
}

func TestATableIsEmittedWhileItIsMerged(t *testing.T) {
	// Scrapes emit the table while the one reading Kea merges pages into it:
	// each sees a whole table, the one before a merge or the one after.

	// Arrange
	var table leaseTable
	page := twoLeasePage(t)
	var largest atomic.Int64
	var emitters sync.WaitGroup

	// Act
	for range 4 {
		emitters.Go(func() {
			for range 100 {
				emitted := int64(len(promtest.CollectAll(tableCollector{&table})))
				for current := largest.Load(); emitted > current && !largest.CompareAndSwap(current, emitted); {
					current = largest.Load()
				}
			}
		})
	}
	for range 100 {
		table.merge(page, tableTime)
	}
	emitters.Wait()

	// Assert
	if got := largest.Load(); got > 2 {
		t.Errorf("a scrape emitted %d series, want at most the page's 2", got)
	}
	if got := cachedAddresses(&table); !slices.Equal(got, []string{"192.0.2.10", "192.0.2.11"}) {
		t.Errorf("the table caches %v, want the page's leases", got)
	}
}

// benchmarkLeases is the number of leases BenchmarkALeaseTableExposition
// exports: the size the lease export is designed for.
const benchmarkLeases = 50_000

func BenchmarkALeaseTableExposition(b *testing.B) {
	// What one scrape of a table of benchmarkLeases leases costs: emitting
	// the table and writing it as text exposition. Each lease is the
	// captured one with its own address in 198.18.0.0/15 (RFC 2544's range
	// for benchmarks), MAC, client identifier and hostname. Reports the
	// exposition's size as bytes/exposition.

	// Arrange
	arguments := keatest.DerivedArguments(b, capturedLeasePage, func(arguments map[string]any) {
		captured := pageLeases(arguments)[0].(map[string]any)
		leases := make([]any, benchmarkLeases)
		for i := range leases {
			lease := maps.Clone(captured)
			lease["ip-address"] = fmt.Sprintf("198.18.%d.%d", i/256, i%256)
			lease["hw-address"] = fmt.Sprintf("02:00:00:00:%02x:%02x", i/256, i%256)
			lease["client-id"] = fmt.Sprintf("01:02:00:00:00:%02x:%02x", i/256, i%256)
			lease["hostname"] = fmt.Sprintf("host-%d.example", i)
			leases[i] = lease
		}
		arguments["leases"] = leases
	})
	page, err := leasePageRequest{limit: benchmarkLeases + 1}.decode(arguments)
	if err != nil || len(page.leases) != benchmarkLeases {
		b.Fatalf("decode the table: %d leases, %v; want %d", len(page.leases), err, benchmarkLeases)
	}
	var table leaseTable
	table.merge(page, tableTime)
	registry := prometheus.NewRegistry()
	registry.MustRegister(tableCollector{&table})
	var exposition bytes.Buffer

	// Act
	for b.Loop() {
		exposition.Reset()
		families, err := registry.Gather()
		if err != nil {
			b.Fatalf("gather: %v", err)
		}
		encoder := expfmt.NewEncoder(&exposition, expfmt.NewFormat(expfmt.TypeTextPlain))
		for _, family := range families {
			if err := encoder.Encode(family); err != nil {
				b.Fatalf("encode: %v", err)
			}
		}
	}
	b.ReportMetric(float64(exposition.Len()), "bytes/exposition")
}
