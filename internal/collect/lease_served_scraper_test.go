package collect

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
)

// Tests for lease_served_scraper.go: rounds of the active lease export.

// keaReporting returns a pagingKea holding leaseAddresses whose status-get
// answers with the capture called status.
func keaReporting(t *testing.T, status string) *pagingKea {
	t.Helper()
	kea := newPagingKea(t, leaseAddresses...)
	kea.Replies[cmdStatusGet] = keatest.Arguments(t, status)
	return kea
}

func TestTheActiveExportSendsStatusGetThenLeasePagesAndReportsEach(t *testing.T) {
	// The leases a round exports are picked by the HA list of its own
	// status-get, so status-get is sent before the lease pages, and each
	// command still has its own health.

	// Arrange
	kea := keaReporting(t, keatest.StatusGet)
	runner := NewRoundRunner(kea, activeOptions(leaseInterval), logtest.QuietLogger, clocktest.At(readerStart).Now)

	// Act
	families := gather(t, t.Context(), runner)

	// Assert
	want := []string{"statistic-get-all", cmdStatusGet, cmdLease4GetPage, cmdLease4GetPage, cmdLease4GetPage}
	if sent := kea.Commands(); !slices.Equal(sent, want) {
		t.Errorf("a round sent %q, want %q", sent, want)
	}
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
