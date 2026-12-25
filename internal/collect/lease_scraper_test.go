package collect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	dto "github.com/prometheus/client_model/go"
)

// Tests for lease_scraper.go and lease_page_read.go: a round that reads and
// exports Kea's leases, those of the active export picked by the HA list of
// the round's own status-get. The tests of pages judged against the round's
// deadline run in a synctest bubble, whose clock moves only when every
// goroutine in it is blocked.

// leaseInterval is the refresh interval of a test's lease export.
const leaseInterval = 3 * time.Minute

// leaseOptions turn the lease export on, two leases a page, a read of the
// whole table every interval.
func leaseOptions(interval time.Duration) Options {
	return Options{Leases: LeaseOptions{Export: leaseExportAll, RefreshInterval: interval, PageSize: 2}}
}

// leaseAddresses are the leases a test's Kea starts with: three pages of
// two.
var leaseAddresses = []string{"192.0.2.10", "192.0.2.11", "192.0.2.12", "192.0.2.13", "192.0.2.14"}

// exportedIPs returns the ip label of every lease series in families, in
// address order.
func exportedIPs(t *testing.T, families []*dto.MetricFamily) []string {
	t.Helper()
	ips := promtest.LabelValues(families, "kea_dhcp4_lease_expiry_time_seconds", "ip")
	slices.SortFunc(ips, func(left, right string) int { return addressOf(t, left).Compare(addressOf(t, right)) })
	return ips
}

// leasePageCalls counts the lease4-get-page calls kea received.
func leasePageCalls(kea *collecttest.Kea) int {
	calls := 0
	for _, command := range kea.Commands() {
		if command == cmdLease4GetPage {
			calls++
		}
	}
	return calls
}

// gather runs one round of runner under ctx and returns its families.
func gather(t *testing.T, ctx context.Context, runner *RoundRunner) []*dto.MetricFamily {
	t.Helper()
	families, err := runner.Gather(ctx)
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	return families
}

// leaseCommandUp is kea_command_up for lease4-get-page in families.
func leaseCommandUp(families []*dto.MetricFamily) float64 {
	return promtest.ValuesByLabel(families, "kea_command_up", "command")[cmdLease4GetPage]
}

// loggedLeaseFailures returns the error of each record logging a failed
// lease4-get-page.
func loggedLeaseFailures(records *logtest.Records) []error {
	var failures []error
	for _, record := range records.All() {
		if record.Message == "control command failed" && record.Attrs["command"].String() == cmdLease4GetPage {
			err, _ := record.Attrs["err"].Any().(error)
			failures = append(failures, err)
		}
	}
	return failures
}

func TestTheLeaseExportOffSendsNoLeaseCommand(t *testing.T) {
	// With the lease export off, a round sends only the commands it always
	// has, and exports no lease family.

	// Arrange
	kea := newPagingKea(t, leaseAddresses...)
	runner := NewRoundRunner(kea, Options{}, logtest.QuietLogger, clocktest.Stopped)

	// Act
	families := gather(t, t.Context(), runner)

	// Assert
	if calls := leasePageCalls(kea.Kea); calls != 0 {
		t.Errorf("sent lease4-get-page %d times, want never", calls)
	}
	if size := promtest.FamilySize(families, "kea_dhcp4_lease_expiry_time_seconds"); size != 0 {
		t.Errorf("exported %d lease series, want none", size)
	}
}

func TestTheFirstRoundReadsEveryPageAndExportsEveryLease(t *testing.T) {
	// The first read of the table is not paced: the first round reads every
	// page, exports every lease, and says when the read ended, as the last
	// page arrived.

	// Arrange
	kea := newPagingKea(t, leaseAddresses...)
	clock := clocktest.At(readerStart)
	kea.OnCall = func(command string) {
		if command == cmdLease4GetPage {
			clock.Advance(1500 * time.Millisecond)
		}
	}
	runner := NewRoundRunner(kea, leaseOptions(leaseInterval), logtest.QuietLogger, clock.Now)

	// Act
	families := gather(t, t.Context(), runner)

	// Assert
	if ips := exportedIPs(t, families); !slices.Equal(ips, leaseAddresses) {
		t.Errorf("exported %v, want %v", ips, leaseAddresses)
	}
	if calls := leasePageCalls(kea.Kea); calls != 3 {
		t.Errorf("sent lease4-get-page %d times, want 3 pages of up to 2", calls)
	}
	wantRead := float64(readerStart.Add(4500*time.Millisecond).UnixNano()) / float64(time.Second)
	if up, read := promtest.SumOf(families, "kea_up"), promtest.SumOf(families, "kea_exporter_lease_table_read_time_seconds"); up != 1 ||
		leaseCommandUp(families) != 1 || read != wantRead {
		t.Errorf("kea_up %v, lease4-get-page up %v, read time %v; want 1, 1, %v", up, leaseCommandUp(families), read, wantRead)
	}
}

func TestARoundThatPanicsWhileReadingLeavesTheNextFreeToRead(t *testing.T) {
	// client_golang recovers a panic in a round and the exporter goes on;
	// the cursor the panicking round held is given up all the same, or no
	// later round would read a page again and the leases would stay as
	// they were, with no error.

	// Arrange
	kea := newPagingKea(t, leaseAddresses...)
	panicked := false
	kea.OnCall = func(command string) {
		if command == cmdLease4GetPage && !panicked {
			panicked = true
			panic("reading a page failed unexpectedly")
		}
	}
	runner := NewRoundRunner(kea, leaseOptions(leaseInterval), logtest.QuietLogger, clocktest.At(readerStart).Now)
	if _, err := runner.Gather(t.Context()); err == nil {
		t.Fatal("the first round did not fail: the panic this test needs was not raised")
	}

	// Act
	families := gather(t, t.Context(), runner)

	// Assert
	if ips := exportedIPs(t, families); !slices.Equal(ips, leaseAddresses) {
		t.Errorf("the round after the panic exported %v, want every lease, %v", ips, leaseAddresses)
	}
}

func TestARoundRightAfterAReadSendsNoPage(t *testing.T) {
	// A read of the table that has just ended leaves no page due: the next
	// read is spread over the interval that follows.

	// Arrange
	kea := newPagingKea(t, leaseAddresses...)
	runner := NewRoundRunner(kea, leaseOptions(leaseInterval), logtest.QuietLogger, clocktest.At(readerStart).Now)
	gather(t, t.Context(), runner)
	callsBefore := leasePageCalls(kea.Kea)

	// Act
	gather(t, t.Context(), runner)

	// Assert
	if calls := leasePageCalls(kea.Kea) - callsBefore; calls != 0 {
		t.Errorf("a round as the read ended sent %d pages, want none due", calls)
	}
}

func TestALaterReadFollowsKeasLeaseTable(t *testing.T) {
	// Once a read has ended, the next reads its pages as they fall due, and
	// the export follows what Kea holds then: leases gone are dropped, new
	// ones added.

	// Arrange
	kea := newPagingKea(t, leaseAddresses...)
	clock := clocktest.At(readerStart)
	runner := NewRoundRunner(kea, leaseOptions(leaseInterval), logtest.QuietLogger, clock.Now)
	gather(t, t.Context(), runner)
	kea.set(t, "192.0.2.10", "192.0.2.12", "192.0.2.15")
	clock.Advance(leaseInterval)

	// Act
	families := gather(t, t.Context(), runner)

	// Assert
	if ips, want := exportedIPs(t, families), []string{"192.0.2.10", "192.0.2.12", "192.0.2.15"}; !slices.Equal(ips, want) {
		t.Errorf("exported %v after the next read, want %v", ips, want)
	}
}

func TestARoundReadsTheTableOnceAtMost(t *testing.T) {
	// However short the interval, a round stops at the end of a read of the
	// whole table: an interval shorter than a read costs one read a round,
	// not reads until the deadline.

	// Arrange
	kea := newPagingKea(t, leaseAddresses...)
	runner := NewRoundRunner(kea, leaseOptions(time.Nanosecond), logtest.QuietLogger, clocktest.At(readerStart).Now)
	round := func() {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		gather(t, ctx, runner)
	}
	round()
	callsBefore := leasePageCalls(kea.Kea)

	// Act
	round()

	// Assert
	if calls := leasePageCalls(kea.Kea) - callsBefore; calls != 3 {
		t.Errorf("a round sent %d pages, want one read of 3", calls)
	}
}

func TestASlowPageDoesNotHoldBackTheNextRoundsPages(t *testing.T) {
	// A page's time is not carried into the next round. Judged by it, a
	// round given the same time would have less than twice it left before
	// its first page, and so would every round after: the lease export would
	// freeze for good with nothing failed, and only a stale read time would
	// show it. A round given 500 ms runs 400 ms, answerMargin short of it;
	// each page takes 250 ms, so the first round reads one page and has
	// 150 ms left, less than twice 250 ms, for a second. The next round,
	// given 500 ms too, starts its first page with 400 ms left and reads it.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		kea := newPagingKea(t, leaseAddresses...)
		kea.OnCall = takingTime(map[string]time.Duration{cmdLease4GetPage: 250 * time.Millisecond})
		runner := NewRoundRunner(kea, leaseOptions(leaseInterval), logtest.QuietLogger, clocktest.At(readerStart).Now)
		first := gather(t, deadlineAfter(t, 500*time.Millisecond), runner)
		pagesInFirst := leasePageCalls(kea.Kea)
		if pagesInFirst != 1 || leaseCommandUp(first) != 1 {
			t.Fatalf("the round with the slow page sent %d pages with lease4-get-page up %v, want 1 page that fit and 1",
				pagesInFirst, leaseCommandUp(first))
		}

		// Act
		next := gather(t, deadlineAfter(t, 500*time.Millisecond), runner)

		// Assert
		if pages, up := leasePageCalls(kea.Kea)-pagesInFirst, promtest.SumOf(next, "kea_up"); pages != 1 || up != 1 || leaseCommandUp(next) != 1 {
			t.Errorf("the next round sent %d pages with kea_up %v, lease4-get-page up %v; want 1 page, reading resumed, 1, 1",
				pages, up, leaseCommandUp(next))
		}
	})
}

func TestAFailedPageDoesNotHoldBackTheNextRoundsPages(t *testing.T) {
	// A page that hangs until its round's deadline cuts it ends that round's
	// reading only: the next round, Kea answering again, reads the whole
	// table. The cut page took the whole round; judged by that, every later
	// round would have less than twice it left and send no page, so the
	// cached leases would go stale for good, with nothing failed. Each page
	// takes 50 ms of a round given 1100 ms, which runs 1000 ms, answerMargin
	// short of it; in the round between, Kea holds the page 2 s.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		kea := newPagingKea(t, leaseAddresses...)
		answering := takingTime(map[string]time.Duration{cmdLease4GetPage: 50 * time.Millisecond})
		kea.OnCall = answering
		clock := clocktest.At(readerStart)
		runner := NewRoundRunner(kea, leaseOptions(leaseInterval), logtest.QuietLogger, clock.Now)
		gather(t, deadlineAfter(t, 1100*time.Millisecond), runner)
		clock.Advance(leaseInterval)
		kea.OnCall = takingTime(map[string]time.Duration{cmdLease4GetPage: 2 * time.Second})
		cut := gather(t, deadlineAfter(t, 1100*time.Millisecond), runner)
		if leaseCommandUp(cut) != 0 {
			t.Fatalf("the round whose page Kea held has lease4-get-page up %v, want 0: the page was not cut", leaseCommandUp(cut))
		}
		clock.Advance(leaseInterval)
		kea.OnCall = answering
		pagesBefore := leasePageCalls(kea.Kea)

		// Act
		families := gather(t, deadlineAfter(t, 1100*time.Millisecond), runner)

		// Assert
		if pages := leasePageCalls(kea.Kea) - pagesBefore; pages != 3 {
			t.Errorf("the round after the cut page sent %d pages, want the 3 of the table", pages)
		}
		if up := promtest.SumOf(families, "kea_up"); up != 1 || leaseCommandUp(families) != 1 {
			t.Errorf("kea_up %v, lease4-get-page up %v; want 1 and 1", up, leaseCommandUp(families))
		}
	})
}

func TestAFailedPageLeavesTheCachedLeasesStanding(t *testing.T) {
	// A page that fails once leases are cached costs only freshness: the
	// cached leases are still exported, kea_up stays 1, and lease4-get-page
	// says it failed.

	// Arrange
	kea := newPagingKea(t, leaseAddresses...)
	clock := clocktest.At(readerStart)
	runner := NewRoundRunner(kea, leaseOptions(leaseInterval), logtest.QuietLogger, clock.Now)
	gather(t, t.Context(), runner)
	kea.Errs = map[string]error{cmdLease4GetPage: errors.New("refused")}
	clock.Advance(leaseInterval)

	// Act
	families := gather(t, t.Context(), runner)

	// Assert
	if ips := exportedIPs(t, families); !slices.Equal(ips, leaseAddresses) {
		t.Errorf("exported %v, want the cached %v", ips, leaseAddresses)
	}
	if up := promtest.SumOf(families, "kea_up"); up != 1 || leaseCommandUp(families) != 0 {
		t.Errorf("kea_up %v, lease4-get-page up %v; want 1 and 0", up, leaseCommandUp(families))
	}
}

func TestAFailedPageWithNothingCachedFailsTheScrape(t *testing.T) {
	// Until a page has been read, nothing stands in for a failed one: the
	// leases are missing, so kea_up is 0.
	tests := []struct {
		name  string
		reply json.RawMessage
		err   error
	}{
		{"a refused page", nil, errors.New("refused")},
		{"a page that cannot be read", json.RawMessage(`[1]`), nil},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := collecttest.HealthyKea(t)
			kea.Replies[cmdLease4GetPage] = testCase.reply
			if testCase.err != nil {
				kea.Errs = map[string]error{cmdLease4GetPage: testCase.err}
			}
			runner := NewRoundRunner(kea, leaseOptions(leaseInterval), logtest.QuietLogger, clocktest.Stopped)

			// Act
			families := gather(t, t.Context(), runner)

			// Assert
			if up := promtest.SumOf(families, "kea_up"); up != 0 || leaseCommandUp(families) != 0 {
				t.Errorf("kea_up %v, lease4-get-page up %v; want 0 and 0", up, leaseCommandUp(families))
			}
		})
	}
}

func TestAFailedPageIsLoggedOnceSayingWhetherKeaLacksTheHook(t *testing.T) {
	// A failed page is logged once, by the round, with its error. Kea
	// answers a command no hook provides as unsupported, and that error says
	// which hook the lease export needs; any other failure does not.
	tests := []struct {
		name     string
		err      error
		wantHook bool
	}{
		{"unsupported", fmt.Errorf("result 2: %w", errors.ErrUnsupported), true},
		{"refused", errors.New("refused"), false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newPagingKea(t, leaseAddresses...)
			kea.Errs = map[string]error{cmdLease4GetPage: testCase.err}
			logger, records := logtest.CapturingLogger(slog.LevelInfo)
			runner := NewRoundRunner(kea, leaseOptions(leaseInterval), logger, clocktest.Stopped)

			// Act
			gather(t, t.Context(), runner)

			// Assert
			failures := loggedLeaseFailures(records)
			if len(failures) != 1 || len(records.All()) != 1 {
				t.Fatalf("logged %d lease4-get-page failures among %d records, want that one alone", len(failures), len(records.All()))
			}
			if hook := errors.Is(failures[0], errNoLeaseCommandsHook); hook != testCase.wantHook || !errors.Is(failures[0], testCase.err) {
				t.Errorf("logged %v; want the failure itself, naming the missing hook %v", failures[0], testCase.wantHook)
			}
		})
	}
}

func TestTwoRoundsAtOnceShareOneReader(t *testing.T) {
	// A round that finds another reading Kea's leases exports the cache as
	// it is rather than wait or read the same pages again.

	// Arrange: the first lease page holds its round until the other has run.
	kea := newPagingKea(t, leaseAddresses...)
	entered, release := make(chan struct{}), make(chan struct{})
	var leaseCalls atomic.Int32
	kea.OnCall = func(command string) {
		if command == cmdLease4GetPage && leaseCalls.Add(1) == 1 {
			close(entered)
			<-release
		}
	}
	runner := NewRoundRunner(kea, leaseOptions(leaseInterval), logtest.QuietLogger, clocktest.Stopped)
	reading := make(chan error, 1)
	go func() {
		_, err := runner.Gather(t.Context())
		reading <- err
	}()
	<-entered

	// Act
	families, err := runner.Gather(t.Context())
	callsWhileHeld := leaseCalls.Load()
	close(release)
	readingErr := <-reading

	// Assert
	if err != nil || readingErr != nil {
		t.Fatalf("gather = %v and %v while reading, want both to succeed", err, readingErr)
	}
	if callsWhileHeld != 1 || promtest.FamilySize(families, "kea_dhcp4_lease_expiry_time_seconds") != 0 {
		t.Errorf("while one round read, the other left %d lease4-get-page calls and exported %d leases; want 1 and the empty cache",
			callsWhileHeld, promtest.FamilySize(families, "kea_dhcp4_lease_expiry_time_seconds"))
	}
}

func TestTheLeaseScraperExportsWhatItsExportSelectsByTheRoundsReadings(t *testing.T) {
	// The lease scraper reads every page whichever leases it exports, and
	// hands its own export and the round's readings to exportSelection: a
	// scraper that dropped either would export a standby's leases, counting
	// each twice beside its partner's, or none of a primary's. Which leases
	// each export selects is exportSelection's own table.
	tests := []struct {
		name   string
		export LeaseExport
		status string
		want   []string
	}{
		{"the all export with a standby's HA list", leaseExportAll, keatest.StatusGetStandby, leaseAddresses},
		{"the active export with a primary's HA list", leaseExportActive, keatest.StatusGet, leaseAddresses},
		{"the active export with a standby's HA list", leaseExportActive, keatest.StatusGetStandby, nil},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newPagingKea(t, leaseAddresses...)
			options := LeaseOptions{Export: testCase.export, RefreshInterval: leaseInterval, PageSize: 2}
			collector := newScraperCollector(newLeaseScraper(options, clocktest.At(readerStart).Now), kea)
			collector.readings = &roundReadings{
				haList:     relationshipsOf(t, keatest.Arguments(t, testCase.status), &collecttest.KeyRecorder{}),
				haListRead: true,
			}

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			if ips, pages := exportedIPs(t, families), leasePageCalls(kea.Kea); !slices.Equal(ips, testCase.want) || pages != 3 {
				t.Errorf("exported %v after %d pages, want %v after all 3", ips, pages, testCase.want)
			}
		})
	}
}

// keaReporting returns a pagingKea holding leaseAddresses whose status-get
// answers with the capture called status.
func keaReporting(t *testing.T, status string) *pagingKea {
	t.Helper()
	kea := newPagingKea(t, leaseAddresses...)
	kea.Replies[cmdStatusGet] = keatest.Arguments(t, status)
	return kea
}

func TestTheActiveExportExportsWhatItsStatusGetServesAndReportsEachCommand(t *testing.T) {
	// The leases a round of the active export exports are picked by the HA
	// list of its own status-get: a primary's exports every lease it read.
	// status-get and lease4-get-page each keep their own health, so an alert
	// on one is not set off by the other.

	// Arrange
	kea := keaReporting(t, keatest.StatusGet)
	runner := NewRoundRunner(kea, activeOptions(leaseInterval), logtest.QuietLogger, clocktest.At(readerStart).Now)

	// Act
	families := gather(t, t.Context(), runner)

	// Assert
	up := promtest.ValuesByLabel(families, "kea_command_up", "command")
	if up[cmdStatusGet] != 1 || up[cmdLease4GetPage] != 1 {
		t.Errorf("kea_command_up = %v, want 1 for status-get and for lease4-get-page", up)
	}
	if ips := exportedIPs(t, families); !slices.Equal(ips, leaseAddresses) {
		t.Errorf("the primary exported %v, want %v", ips, leaseAddresses)
	}
}

func TestAStandbyReadsTheTableButExportsNoLease(t *testing.T) {
	// In the active export a hot-standby standby serves no lease, so it
	// exports none, but it reads the table all the same, so that it can
	// export them the moment it takes over.

	// Arrange
	kea := keaReporting(t, keatest.StatusGetStandby)
	runner := NewRoundRunner(kea, activeOptions(leaseInterval), logtest.QuietLogger, clocktest.At(readerStart).Now)

	// Act
	families := gather(t, t.Context(), runner)

	// Assert
	read := promtest.FamilySize(families, "kea_exporter_lease_table_read_time_seconds")
	if ips, pages := exportedIPs(t, families), leasePageCalls(kea.Kea); len(ips) != 0 || pages != 3 || read != 1 {
		t.Errorf("exported %v after %d pages, read time series %d; want none after all 3 pages, and the read time", ips, pages, read)
	}
}

func TestAStandbyThatTakesOverExportsWhatItReadAtOnce(t *testing.T) {
	// When its partner goes down and the standby takes the primary's scope,
	// the next round exports every lease from the table it read as the
	// standby, before any page is due again.

	// Arrange
	kea := keaReporting(t, keatest.StatusGetStandby)
	runner := NewRoundRunner(kea, activeOptions(leaseInterval), logtest.QuietLogger, clocktest.At(readerStart).Now)
	gather(t, t.Context(), runner)
	pagesBefore := leasePageCalls(kea.Kea)
	kea.Replies[cmdStatusGet] = keatest.Arguments(t, keatest.StatusGetPartnerDown)

	// Act
	families := gather(t, t.Context(), runner)

	// Assert
	if ips, pages := exportedIPs(t, families), leasePageCalls(kea.Kea)-pagesBefore; !slices.Equal(ips, leaseAddresses) || pages != 0 {
		t.Errorf("exported %v after %d more pages, want %v with none", ips, pages, leaseAddresses)
	}
}

func TestAnActiveExportWhoseStatusGetFailsExportsNoLease(t *testing.T) {
	// A server whose Kea stops answering cannot say which leases it serves,
	// and its partner may be taking them over: exporting the leases it
	// cached would count each twice. So a round whose status-get fails, or
	// whose HA list cannot be read, exports none, though it reads the pages
	// that are due as any round does.
	tests := []struct {
		name string
		fail func(t *testing.T, kea *pagingKea)
	}{
		{"status-get failing", func(_ *testing.T, kea *pagingKea) {
			kea.Errs = map[string]error{cmdStatusGet: errKeaRestarting}
		}},
		{"an HA list that is not a list", func(t *testing.T, kea *pagingKea) {
			kea.Replies[cmdStatusGet] = derivedStatus(t, func(arguments map[string]any) {
				arguments[haListField] = "not-a-list"
			})
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := keaReporting(t, keatest.StatusGet)
			testCase.fail(t, kea)
			runner := NewRoundRunner(kea, activeOptions(leaseInterval), logtest.QuietLogger, clocktest.At(readerStart).Now)

			// Act
			families := gather(t, t.Context(), runner)

			// Assert
			up := promtest.ValuesByLabel(families, "kea_command_up", "command")
			if ips, pages := exportedIPs(t, families), leasePageCalls(kea.Kea); len(ips) != 0 || pages != 3 ||
				up[cmdStatusGet] != 0 || up[cmdLease4GetPage] != 1 {
				t.Errorf("exported %v after %d pages, kea_command_up %v; want none after all 3 pages, status-get 0 and lease4-get-page 1",
					ips, pages, up)
			}
		})
	}
}

func TestOverlappingRoundsEachExportByTheirOwnStatusGet(t *testing.T) {
	// Overlapping scrapes each run a round, and the HA list one round's
	// status-get reads picks that round's leases only: a round whose
	// status-get succeeded exports what it serves though another round's
	// failed meanwhile, and a round whose status-get failed exports none
	// though another round's succeeded. The later round finds the earlier
	// one reading and exports the leases cached by its own HA list.
	tests := []struct {
		name                  string
		first, second         func(t *testing.T, kea *pagingKea)
		wantFirst, wantSecond []string
	}{
		{"the first serves, the second's status-get fails",
			func(t *testing.T, kea *pagingKea) {
				kea.Errs, kea.Replies[cmdStatusGet] = nil, keatest.Arguments(t, keatest.StatusGet)
			},
			func(_ *testing.T, kea *pagingKea) { kea.Errs = map[string]error{cmdStatusGet: errKeaRestarting} },
			leaseAddresses, nil},
		{"the first's status-get fails, the second took over",
			func(_ *testing.T, kea *pagingKea) { kea.Errs = map[string]error{cmdStatusGet: errKeaRestarting} },
			func(t *testing.T, kea *pagingKea) {
				kea.Errs, kea.Replies[cmdStatusGet] = nil, keatest.Arguments(t, keatest.StatusGetPartnerDown)
			},
			nil, leaseAddresses},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange: a round reads every lease, a refresh interval passes so
			// pages are due again, and the first lease page of the next round
			// holds it until the other round has run.
			kea := keaReporting(t, keatest.StatusGet)
			clock := clocktest.At(readerStart)
			runner := NewRoundRunner(kea, activeOptions(leaseInterval), logtest.QuietLogger, clock.Now)
			if ips := exportedIPs(t, gather(t, t.Context(), runner)); !slices.Equal(ips, leaseAddresses) {
				t.Fatalf("the round before the overlap exported %v, want %v", ips, leaseAddresses)
			}
			clock.Advance(leaseInterval)
			entered, release := make(chan struct{}), make(chan struct{})
			var releaseOnce sync.Once
			releaseFirst := func() { releaseOnce.Do(func() { close(release) }) }
			// A test that fails before releasing the first round still lets
			// it end.
			t.Cleanup(releaseFirst)
			var leaseCalls atomic.Int32
			kea.OnCall = func(command string) {
				if command == cmdLease4GetPage && leaseCalls.Add(1) == 1 {
					close(entered)
					<-release
				}
			}
			testCase.first(t, kea)
			first := make(chan []string, 1)

			// Act: the first round runs up to its first lease page, the
			// second runs whole, then the first ends.
			go func() {
				families, err := runner.Gather(t.Context())
				if err != nil {
					first <- []string{"gather failed: " + err.Error()}
					return
				}
				first <- promtest.LabelValues(families, "kea_dhcp4_lease_expiry_time_seconds", "ip")
			}()
			select {
			case <-entered:
			case <-time.After(10 * time.Second):
				t.Fatal("the first round sent no lease page")
			}
			testCase.second(t, kea)
			second := exportedIPs(t, gather(t, t.Context(), runner))
			releaseFirst()
			var firstIPs []string
			select {
			case firstIPs = <-first:
			case <-time.After(10 * time.Second):
				t.Fatal("the first round did not end once released")
			}

			// Assert
			slices.SortFunc(firstIPs, func(left, right string) int { return addressOf(t, left).Compare(addressOf(t, right)) })
			if !slices.Equal(firstIPs, testCase.wantFirst) || !slices.Equal(second, testCase.wantSecond) {
				t.Errorf("the first round exported %v and the second %v, want %v and %v",
					firstIPs, second, testCase.wantFirst, testCase.wantSecond)
			}
		})
	}
}
