package collect

import (
	"errors"
	"reflect"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for subnet_refresh_read.go: a round's refresh of subnet identity, its
// calls sent one at a time, stopped by a failed call, and finished by
// settling with the refresher and sending the cached identity. They use the
// detail way, the only way that leaves calls, but pin only what the refresh
// does with them; how the detail way's calls read each subnet is tested in
// subnet_detail_reader_test.go. The
// refresh is the one a subnet scraper's Scrape hands its round, as
// scrapedRefresh gets it.

// scrapeRoom is more metrics than a subnet scraper of the captured subnets
// sends in one Scrape: four subnets and the read time.
const scrapeRoom = 16

// scrapedRefresh runs scraper's Scrape once through recorder, as a round
// does, and returns the refresh it hands the round, failing the test when
// it hands none.
func scrapedRefresh(t *testing.T, scraper subnetScraper, recorder *outcomeRecorder) *subnetRefreshRead {
	t.Helper()
	out := make(chan prometheus.Metric, scrapeRoom)
	read := scraper.Scrape(t.Context(), recorder, &roundReadings{}, out, logtest.QuietLogger)
	refresh, ok := read.(*subnetRefreshRead)
	if !ok {
		t.Fatalf("Scrape returned %T, want the round's refresh", read)
	}
	return refresh
}

// contextScraper returns the subnet scraper that exports the user-context
// key site, refreshed every subnetInterval, reading the time from clock.
func contextScraper(clock *clocktest.Clock) subnetScraper {
	return newSubnetScraper(subnetOptions("site").Subnets, clock.Now, logtest.QuietLogger)
}

// finished is a prometheus.Collector of a refresh's finish: it describes its
// scraper's families and collects what the finish sends.
type finished struct {
	scraper subnetScraper
	refresh *subnetRefreshRead
}

// Describe sends the scraper's families.
func (f finished) Describe(out chan<- *prometheus.Desc) { f.scraper.Describe(out) }

// Collect finishes the refresh.
func (f finished) Collect(out chan<- prometheus.Metric) { f.refresh.finish(out) }

// identitySeries are the families a subnet scraper exports.
var identitySeries = []string{"kea_dhcp4_subnet_info", "kea_exporter_subnet_info_read_time_seconds"}

func TestEachCallOfARoundsRefreshSendsOneCallAndSaysWhetherAnotherFollows(t *testing.T) {
	// The round shares its time between its reads call by call and asks a
	// read for another call only while it says one follows. A call that
	// sent more would take its time from the lease pages; one that said
	// none follows too soon would leave the read for a later round for
	// nothing, and one that said another follows after the last would ask
	// a read with none left.

	// Arrange
	kea := newSubnetKea(t)
	refresh := scrapedRefresh(t, contextScraper(clocktest.At(subnetTime)), newOutcomeRecorder(kea, subnetCommands))
	type call struct {
		sent int
		more bool
	}
	var calls []call

	// Act: one call more than the subnets listed at most.
	for more := true; more && len(calls) <= len(detailedSubnets); {
		sentBefore := len(kea.Calls())
		more = refresh.readNext(t.Context())
		calls = append(calls, call{sent: len(kea.Calls()) - sentBefore, more: more})
	}

	// Assert
	want := []call{{1, true}, {1, true}, {1, true}, {1, false}}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("the calls sent and said another follows %+v, want %+v", calls, want)
	}
}

func TestAFailedCallStopsTheRoundsRefresh(t *testing.T) {
	// A failed call ends the refresh in its round: it says no call follows
	// and has none left, so the round sends nothing more of it and the
	// refresh settles with the failure. One that went on would send the
	// failed call again in the same round, to a Kea that is failing.

	// Arrange
	kea := newSubnetKea(t)
	kea.refuse(2, errors.New("refused"))
	refresh := scrapedRefresh(t, contextScraper(clocktest.At(subnetTime)), newOutcomeRecorder(kea, subnetCommands))
	first := refresh.readNext(t.Context())

	// Act
	more := refresh.readNext(t.Context())

	// Assert
	if !first || more || refresh.callsLeft() {
		t.Errorf("the calls said another follows %v then %v, with calls left %v; want true then false, none left",
			first, more, refresh.callsLeft())
	}
}

func TestARoundsRefreshHasCallsLeftUntilItsLastIsSent(t *testing.T) {
	// The round runs a refresh while it has calls left and asks for none
	// once it has none. Calls left reported after the last would have the
	// round ask a read with none; none reported before would leave the
	// read's last subnets for a later round for nothing.
	tests := []struct {
		name string
		sent int
		want bool
	}{
		{"no call sent", 0, true},
		{"one of four left", 3, true},
		{"every call sent", 4, false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			refresh := scrapedRefresh(t, contextScraper(clocktest.At(subnetTime)), newOutcomeRecorder(kea, subnetCommands))
			for range testCase.sent {
				refresh.readNext(t.Context())
			}

			// Act
			left := refresh.callsLeft()

			// Assert
			if left != testCase.want {
				t.Errorf("callsLeft = %v, want %v", left, testCase.want)
			}
		})
	}
}

func TestFinishingARoundsRefreshCachesAWholeReadAndNothingOfAHalfRead(t *testing.T) {
	// A refresh's finish settles it with the refresher and sends the cache:
	// a read whose calls were all sent is cached and exported in that
	// round, and a read left with calls caches nothing, so a round never
	// exports half a configuration as if it were the whole.
	tests := []struct {
		name string
		sent int
		want string
	}{
		{"every call sent", 4, capturedIdentity},
		{"two of four sent", 2, ""},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			scraper := contextScraper(clocktest.At(subnetTime))
			refresh := scrapedRefresh(t, scraper, newOutcomeRecorder(kea, subnetCommands))
			for range testCase.sent {
				refresh.readNext(t.Context())
			}

			// Act
			families := promtest.Gather(t, finished{scraper: scraper, refresh: refresh})

			// Assert
			if series := promtest.Series(t, families, identitySeries...); series != testCase.want {
				t.Errorf("the finish exported\n%s\nwant\n%s", series, testCase.want)
			}
		})
	}
}

func TestFinishingAFailedRefreshReportsItStaleOnlyWithIdentityCached(t *testing.T) {
	// A refresh that failed with identity cached costs only freshness: its
	// finish reports the failed command stale and exports the cache, so
	// kea_up stays 1 for a Kea that is serving. With nothing cached nothing
	// stands in for it, so the command is reported failed, with its metrics
	// missing, and nothing is exported.
	tests := []struct {
		name        string
		cachedFirst bool
		wantStale   bool
		want        string
	}{
		{"identity cached", true, true, capturedIdentity},
		{"nothing cached", false, false, ""},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			clock := clocktest.At(subnetTime)
			scraper := contextScraper(clock)
			if testCase.cachedFirst {
				whole := scrapedRefresh(t, scraper, newOutcomeRecorder(kea, subnetCommands))
				for sent := 0; whole.callsLeft() && sent < len(detailedSubnets); sent++ {
					whole.readNext(t.Context())
				}
				promtest.Gather(t, finished{scraper: scraper, refresh: whole})
				whole.release()
				kea.setHash(t, otherConfigHash)
				clock.Advance(subnetInterval)
			}
			kea.refuse(1, errors.New("refused"))
			recorder := newOutcomeRecorder(kea, subnetCommands)
			refresh := scrapedRefresh(t, scraper, recorder)
			refresh.readNext(t.Context())

			// Act
			families := promtest.Gather(t, finished{scraper: scraper, refresh: refresh})

			// Assert
			if outcome := recorder.outcome(cmdSubnet4Get); outcome.kind != failed || outcome.stale != testCase.wantStale {
				t.Errorf("subnet4-get went %+v, want failed, stale %v", outcome, testCase.wantStale)
			}
			if series := promtest.Series(t, families, identitySeries...); series != testCase.want {
				t.Errorf("the finish exported\n%s\nwant\n%s", series, testCase.want)
			}
		})
	}
}
