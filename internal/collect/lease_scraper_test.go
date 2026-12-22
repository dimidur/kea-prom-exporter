package collect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	dto "github.com/prometheus/client_model/go"
)

// Tests for lease_scraper.go: a round that exports Kea's leases.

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

func TestASlowPageEndsTheRoundsReadingBeforeItsDeadline(t *testing.T) {
	// A round starts a page only while twice the last page's time is left
	// before its deadline, so a slow Kea leaves the rest of the read for
	// later rounds rather than running the round out of time, and the next
	// round, judging only its own pages, reads again.

	// Arrange: each page takes 250 ms of a round with about 400 ms left,
	// more than half, so a page's time carried into the next round would
	// leave it no page.
	kea := newPagingKea(t, leaseAddresses...)
	kea.OnCall = func(command string) {
		if command == cmdLease4GetPage {
			time.Sleep(250 * time.Millisecond)
		}
	}
	runner := NewRoundRunner(kea, leaseOptions(leaseInterval), logtest.QuietLogger, clocktest.At(readerStart).Now)
	round := func() []*dto.MetricFamily {
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()
		return gather(t, ctx, runner)
	}
	first := round()
	callsInFirst := leasePageCalls(kea.Kea)

	// Act
	round()
	callsInSecond := leasePageCalls(kea.Kea) - callsInFirst

	// Assert
	if callsInFirst != 1 || promtest.SumOf(first, "kea_up") != 1 || leaseCommandUp(first) != 1 {
		t.Errorf("the first round sent %d pages with kea_up %v, lease4-get-page up %v; want 1 page that fit, 1, 1",
			callsInFirst, promtest.SumOf(first, "kea_up"), leaseCommandUp(first))
	}
	if callsInSecond != 1 {
		t.Errorf("the next round sent %d pages, want 1: reading resumes", callsInSecond)
	}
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

func TestAPageFitsWithTwiceTheLastPagesTimeLeft(t *testing.T) {
	// A page starts only with twice the last page's time left before the
	// deadline, a first page whenever the deadline has not passed, and any
	// page without a deadline.
	tests := []struct {
		name         string
		left         time.Duration
		hasDeadline  bool
		lastPageTook time.Duration
		want         bool
	}{
		{"no deadline", 0, false, time.Hour, true},
		{"a first page before the deadline", time.Second, true, 0, true},
		{"a first page past the deadline", -time.Second, true, 0, false},
		{"more than twice left", 3 * time.Second, true, time.Second, true},
		{"less than twice left", time.Second, true, time.Second, false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			ctx := context.Background()
			if testCase.hasDeadline {
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, time.Now().Add(testCase.left))
				defer cancel()
			}

			// Act
			fits := pageFits(ctx, testCase.lastPageTook)

			// Assert
			if fits != testCase.want {
				t.Errorf("pageFits = %v, want %v", fits, testCase.want)
			}
		})
	}
}
