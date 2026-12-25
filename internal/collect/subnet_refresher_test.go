package collect

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
)

// Tests for subnet_refresher.go: when subnet identity is read again, and
// what a refresh stores. The refresher reads its time from a clocktest
// clock; the tests of a read cut short by its deadline run in a synctest
// bubble, whose clock moves only when every goroutine in it is blocked.

// subnetInterval is the refresh interval of a test's subnet export.
const subnetInterval = 5 * time.Minute

// refreshed is what one refresh did: the commands it sent, the error it
// ended with, and the recorder it sent them through.
type refreshed struct {
	sent     []string
	err      error
	recorder *outcomeRecorder
}

// refresherOf returns the refresher that stores in cache, with user-context
// when wantContext is true, every subnetInterval, reading the time from
// clock.
func refresherOf(cache *subnetCache, wantContext bool, clock *clocktest.Clock) *subnetRefresher {
	return newSubnetRefresher(cache, newSubnetInfo(nil), newSubnetSourceReader(wantContext), subnetInterval, clock.Now)
}

// refreshThrough holds refresher's slot, refreshes it once under ctx
// through kea, logging to log, and releases the slot, failing the test if
// another holds it.
func refreshThrough(t *testing.T, ctx context.Context, refresher *subnetRefresher, kea *subnetKea, log *slog.Logger) refreshed {
	t.Helper()
	before := len(kea.Calls())
	recorder := newOutcomeRecorder(kea, subnetCommands)
	if !refresher.tryHold() {
		t.Fatal("the refresher is held by another")
	}
	defer refresher.release()
	err := refresher.refresh(ctx, recorder, log)
	return refreshed{sent: commandsAfter(kea, before), err: err, recorder: recorder}
}

// refreshQuietly refreshes refresher once through kea, as refreshThrough
// does, logging nowhere and failing the test if the refresh fails.
func refreshQuietly(t *testing.T, ctx context.Context, refresher *subnetRefresher, kea *subnetKea) {
	t.Helper()
	if done := refreshThrough(t, ctx, refresher, kea, logtest.QuietLogger); done.err != nil {
		t.Fatalf("refresh: %v", done.err)
	}
}

// refreshFailing refreshes refresher once through kea, as refreshThrough
// does, logging nowhere and failing the test if the refresh succeeds.
func refreshFailing(t *testing.T, ctx context.Context, refresher *subnetRefresher, kea *subnetKea) {
	t.Helper()
	if done := refreshThrough(t, ctx, refresher, kea, logtest.QuietLogger); done.err == nil {
		t.Fatal("the refresh meant to fail succeeded")
	}
}

// listRead is what a refresh that reads subnet4-list sends.
var listRead = []string{cmdListCommands, cmdSubnet4List}

func TestUntilAReadFirstSucceedsEveryRefreshIsDue(t *testing.T) {
	// Until identity is first read there is nothing to export, so a Kea
	// that is down at start is asked again every round rather than an
	// interval later, and the export appears as soon as Kea can give it.

	// Arrange
	kea := newSubnetKea(t)
	refusal := errors.New("refused")
	kea.Errs = map[string]error{cmdListCommands: refusal}
	refresher := refresherOf(&subnetCache{}, false, clocktest.At(subnetTime))
	var attempts []refreshed

	// Act
	for range 3 {
		attempts = append(attempts, refreshThrough(t, t.Context(), refresher, kea, logtest.QuietLogger))
	}

	// Assert
	for i, attempt := range attempts {
		if !errors.Is(attempt.err, refusal) || !slices.Equal(attempt.sent, []string{cmdListCommands}) {
			t.Errorf("attempt %d at the same instant sent %q and failed with %v; want list-commands again, refused",
				i+1, attempt.sent, attempt.err)
		}
	}
}

func TestARefreshIsDueAnIntervalAfterTheLastSuccess(t *testing.T) {
	// Identity changes only when Kea is reconfigured, so once read it is
	// read again an interval later, not every round; the interval is the
	// lag the subnet_info help text promises, so the refresh is due exactly
	// at it, not a round later.
	tests := []struct {
		name  string
		after time.Duration
		want  []string
	}{
		{"at once", 0, nil},
		{"a millisecond short of the interval", subnetInterval - time.Millisecond, nil},
		{"at the interval", subnetInterval, listRead},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			clock := clocktest.At(subnetTime)
			refresher := refresherOf(&subnetCache{}, false, clock)
			refreshQuietly(t, t.Context(), refresher, kea)
			clock.Advance(testCase.after)

			// Act
			done := refreshThrough(t, t.Context(), refresher, kea, logtest.QuietLogger)

			// Assert
			if done.err != nil || !slices.Equal(done.sent, testCase.want) {
				t.Errorf("a refresh %v after a success sent %q, %v; want %q, nil", testCase.after, done.sent, done.err, testCase.want)
			}
		})
	}
}

func TestAFailedRefreshAfterASuccessIsDueAgainAnIntervalAfterTheFailure(t *testing.T) {
	// Once identity is cached, a Kea that keeps failing is asked again an
	// interval after the failure rather than every round: the cache stands
	// in meanwhile, and a failing Kea is not loaded with a read each round.
	// The interval runs from when the failure came, not from when the
	// refresh began: subnet4-list here takes failTime to fail, so a refresh
	// an interval after the start is still short of it.
	const failTime = time.Minute
	tests := []struct {
		name  string
		after time.Duration
		want  []string
	}{
		{"at once", 0, nil},
		{"an interval after the refresh began", subnetInterval - failTime, nil},
		{"a millisecond short of an interval after the failure", subnetInterval - time.Millisecond, nil},
		{"an interval after the failure", subnetInterval, listRead},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			clock := clocktest.At(subnetTime)
			refresher := refresherOf(&subnetCache{}, false, clock)
			refreshQuietly(t, t.Context(), refresher, kea)
			clock.Advance(subnetInterval)
			kea.Errs = map[string]error{cmdSubnet4List: errors.New("refused")}
			kea.OnCall = func(command string) {
				if command == cmdSubnet4List {
					clock.Advance(failTime)
				}
			}
			refreshFailing(t, t.Context(), refresher, kea)
			kea.Errs, kea.OnCall = nil, nil
			clock.Advance(testCase.after)

			// Act
			done := refreshThrough(t, t.Context(), refresher, kea, logtest.QuietLogger)

			// Assert
			if done.err != nil || !slices.Equal(done.sent, testCase.want) {
				t.Errorf("a refresh %v after the failure sent %q, %v; want %q, nil", testCase.after, done.sent, done.err, testCase.want)
			}
		})
	}
}

func TestAnIntervalOfZeroOrLessRefreshesEveryRound(t *testing.T) {
	// An interval of 0 or less asks for identity read every scrape, as the
	// option says, for whoever wants no lag at all, after a failure too.
	tests := []struct {
		name     string
		interval time.Duration
	}{
		{"zero", 0},
		{"negative", -time.Minute},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			refresher := newSubnetRefresher(&subnetCache{}, newSubnetInfo(nil), newSubnetSourceReader(false), testCase.interval,
				clocktest.Stopped)
			refreshQuietly(t, t.Context(), refresher, kea)
			kea.Errs = map[string]error{cmdSubnet4List: errors.New("refused")}
			refreshFailing(t, t.Context(), refresher, kea)
			kea.Errs = nil

			// Act
			done := refreshThrough(t, t.Context(), refresher, kea, logtest.QuietLogger)

			// Assert
			if done.err != nil || !slices.Equal(done.sent, listRead) {
				t.Errorf("the next refresh at the same instant sent %q, %v; want %q, nil", done.sent, done.err, listRead)
			}
		})
	}
}

func TestARefreshCachesWhatItReadWithItsHashAndTime(t *testing.T) {
	// The cache is what every round exports: each subnet read, the hash a
	// later refresh compares with, and when it was read, which an alert on a
	// stale cache reads. subnet4-list carries no hash, so its cache has none.
	tests := []struct {
		name        string
		capture     string
		wantContext bool
		wantHash    string
	}{
		{"subnet4-list", keatest.ListCommands321, false, ""},
		{"subnet4-list and subnet4-get", keatest.ListCommands321, true, capturedConfigHash},
		{"config-get", keatest.ListCommandsNoSubnetCmds321, false, capturedConfigHash},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			kea.Replies[cmdListCommands] = keatest.Arguments(t, testCase.capture)
			cache := &subnetCache{}
			refresher := refresherOf(cache, testCase.wantContext, clocktest.At(subnetTime))

			// Act
			done := refreshThrough(t, t.Context(), refresher, kea, logtest.QuietLogger)

			// Assert
			cached, ok := cache.load()
			if done.err != nil || !ok || cached.hash != testCase.wantHash || len(cached.info) != 4 ||
				!cached.readAt.Equal(subnetTime) {
				t.Errorf("refresh %v cached %v: hash %q, %d series, read at %v; want hash %q, 4 series, read at %v",
					done.err, ok, cached.hash, len(cached.info), cached.readAt, testCase.wantHash, subnetTime)
			}
		})
	}
}

func TestAnUnchangedConfigurationMovesOnlyTheReadTime(t *testing.T) {
	// A hash found unchanged says the cache is still Kea's identity, so its
	// read time moves on and nothing else does; an unmoved read time would
	// alert on a stale cache while Kea is simply not being reconfigured.

	// Arrange
	kea := newSubnetKea(t)
	withoutTheHook(t, kea)
	cache := &subnetCache{}
	clock := clocktest.At(subnetTime)
	refresher := refresherOf(cache, false, clock)
	refreshQuietly(t, t.Context(), refresher, kea)
	before, _ := cache.load()
	clock.Advance(subnetInterval)

	// Act
	done := refreshThrough(t, t.Context(), refresher, kea, logtest.QuietLogger)

	// Assert
	if want := []string{cmdListCommands, cmdConfigHashGet}; done.err != nil || !slices.Equal(done.sent, want) {
		t.Errorf("the refresh sent %q, %v; want %q, nil", done.sent, done.err, want)
	}
	after, _ := cache.load()
	if want := subnetTime.Add(subnetInterval); !after.readAt.Equal(want) || after.hash != before.hash ||
		!reflect.DeepEqual(after.info, before.info) {
		t.Errorf("the cache was read at %v with hash %q; want read at %v with the same %q and series",
			after.readAt, after.hash, want, before.hash)
	}
}

func TestAPendingReadContinuesAtOnce(t *testing.T) {
	// A read cut short by the round's deadline is not done: the next round
	// goes on with it whatever the interval, and the cache keeps the
	// identity read before until the read ends, so a round never exports
	// half a configuration. Each subnet4-get takes 250 ms, so a deadline
	// 750 ms off fits the calls at 0 and 250 ms.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		kea := newSubnetKea(t)
		slowDetails(kea)
		cache := &subnetCache{}
		clock := clocktest.At(subnetTime)
		refresher := refresherOf(cache, true, clock)
		refreshQuietly(t, t.Context(), refresher, kea)
		kea.setHash(t, otherConfigHash)
		clock.Advance(subnetInterval)
		refreshQuietly(t, deadlineAfter(t, 750*time.Millisecond), refresher, kea)
		pending, _ := cache.load()

		// Act
		done := refreshThrough(t, t.Context(), refresher, kea, logtest.QuietLogger)

		// Assert
		if !pending.readAt.Equal(subnetTime) || pending.hash != capturedConfigHash {
			t.Errorf("while pending the cache was read at %v with hash %q, want the earlier read at %v, %q",
				pending.readAt, pending.hash, subnetTime, capturedConfigHash)
		}
		if want := []string{cmdListCommands, cmdSubnet4Get, cmdSubnet4Get}; done.err != nil || !slices.Equal(done.sent, want) {
			t.Errorf("the refresh at the same instant sent %q, %v; want %q, nil", done.sent, done.err, want)
		}
		if after, _ := cache.load(); !after.readAt.Equal(subnetTime.Add(subnetInterval)) || after.hash != otherConfigHash ||
			len(after.info) != 4 {
			t.Errorf("the finished read cached %d series read at %v with hash %q; want 4 at %v, %q",
				len(after.info), after.readAt, after.hash, subnetTime.Add(subnetInterval), otherConfigHash)
		}
	})
}

func TestAReadUnderWayThatFailedGoesOnAnIntervalAfterTheFailure(t *testing.T) {
	// A read under way that fails is not retried at once, as a read cut
	// short by its deadline would be: Kea is failing, and with identity
	// cached the next refresh is due an interval on, as after any failure,
	// whether subnet4-get failed or list-commands did before the read could
	// go on. That refresh goes on at the subnet the read stopped at, without
	// the hash or the list. Each subnet4-get takes 250 ms, so a deadline
	// 750 ms off fits the calls at 0 and 250 ms.
	tests := []struct {
		name    string
		failing string
		after   time.Duration
		want    []string
		wantIDs []uint32
	}{
		{"subnet4-get failed, at once", cmdSubnet4Get, 0, nil, nil},
		{"subnet4-get failed, an interval later", cmdSubnet4Get, subnetInterval,
			[]string{cmdListCommands, cmdSubnet4Get, cmdSubnet4Get}, []uint32{3, 4}},
		{"list-commands failed, at once", cmdListCommands, 0, nil, nil},
		{"list-commands failed, an interval later", cmdListCommands, subnetInterval,
			[]string{cmdListCommands, cmdSubnet4Get, cmdSubnet4Get}, []uint32{3, 4}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Arrange
				kea := newSubnetKea(t)
				slowDetails(kea)
				clock := clocktest.At(subnetTime)
				refresher := refresherOf(&subnetCache{}, true, clock)
				refreshQuietly(t, t.Context(), refresher, kea)
				kea.setHash(t, otherConfigHash)
				clock.Advance(subnetInterval)
				refreshQuietly(t, deadlineAfter(t, 750*time.Millisecond), refresher, kea)
				kea.Errs = map[string]error{testCase.failing: errors.New("refused")}
				refreshFailing(t, t.Context(), refresher, kea)
				kea.Errs = nil
				askedBefore := len(detailIDs(t, kea))
				clock.Advance(testCase.after)

				// Act
				done := refreshThrough(t, t.Context(), refresher, kea, logtest.QuietLogger)

				// Assert
				if done.err != nil || !slices.Equal(done.sent, testCase.want) {
					t.Errorf("the refresh %v after the failure sent %q, %v; want %q, nil", testCase.after, done.sent, done.err, testCase.want)
				}
				if ids := detailIDs(t, kea)[askedBefore:]; !slices.Equal(ids, testCase.wantIDs) {
					t.Errorf("the refresh asked for %v, want %v", ids, testCase.wantIDs)
				}
			})
		})
	}
}

func TestAFirstReadThatFailedUnderWayGoesOnAtOnce(t *testing.T) {
	// Until a refresh first succeeds there is nothing to export, so every
	// refresh is due: a first read cut short by its deadline, then stopped
	// by a failure, goes on at the next round at once, at the subnet it
	// stopped at. Waiting an interval there would leave the export empty for
	// that long over one failed command. Each subnet4-get takes 250 ms, so a
	// deadline 750 ms off fits the calls at 0 and 250 ms.
	tests := []struct {
		name    string
		failing string
	}{
		{"subnet4-get failed", cmdSubnet4Get},
		{"list-commands failed", cmdListCommands},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Arrange
				kea := newSubnetKea(t)
				slowDetails(kea)
				cache := &subnetCache{}
				refresher := refresherOf(cache, true, clocktest.At(subnetTime))
				refreshQuietly(t, deadlineAfter(t, 750*time.Millisecond), refresher, kea)
				kea.Errs = map[string]error{testCase.failing: errors.New("refused")}
				refreshFailing(t, t.Context(), refresher, kea)
				kea.Errs = nil
				askedBefore := len(detailIDs(t, kea))

				// Act
				done := refreshThrough(t, t.Context(), refresher, kea, logtest.QuietLogger)

				// Assert
				if want := []string{cmdListCommands, cmdSubnet4Get, cmdSubnet4Get}; done.err != nil || !slices.Equal(done.sent, want) {
					t.Errorf("the refresh at the same instant sent %q, %v; want %q, nil", done.sent, done.err, want)
				}
				if ids := detailIDs(t, kea)[askedBefore:]; !slices.Equal(ids, []uint32{3, 4}) {
					t.Errorf("the refresh asked for %v, want 3, 4", ids)
				}
				if cached, ok := cache.load(); !ok || len(cached.info) != 4 {
					t.Errorf("the finished read cached %d series (%v), want 4", len(cached.info), ok)
				}
			})
		})
	}
}

func TestAResumedReadCutShortAgainGoesOnAtOnce(t *testing.T) {
	// A read a failure stopped waits for the next refresh due, but once that
	// refresh resumes it, it is under way again: cut short by the round's
	// deadline then, it goes on at the next round at once rather than an
	// interval later, or a Kea with many subnets would take an interval per
	// round's worth of them. Each subnet4-get takes 250 ms: a deadline
	// 750 ms off fits the calls at 0 and 250 ms; one 500 ms off fits the
	// call at 0 alone, since the one at 250 ms would need 500 ms left.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		kea := newSubnetKea(t)
		slowDetails(kea)
		clock := clocktest.At(subnetTime)
		refresher := refresherOf(&subnetCache{}, true, clock)
		refreshQuietly(t, t.Context(), refresher, kea)
		kea.setHash(t, otherConfigHash)
		clock.Advance(subnetInterval)
		refreshQuietly(t, deadlineAfter(t, 750*time.Millisecond), refresher, kea)
		kea.Errs = map[string]error{cmdSubnet4Get: errors.New("refused")}
		refreshFailing(t, t.Context(), refresher, kea)
		kea.Errs = nil
		clock.Advance(subnetInterval)
		askedBefore := len(detailIDs(t, kea))
		refreshQuietly(t, deadlineAfter(t, 500*time.Millisecond), refresher, kea)
		askedResuming := detailIDs(t, kea)[askedBefore:]

		// Act
		done := refreshThrough(t, t.Context(), refresher, kea, logtest.QuietLogger)

		// Assert
		if !slices.Equal(askedResuming, []uint32{3}) {
			t.Errorf("the resumed read asked for %v, want 3 alone", askedResuming)
		}
		if want := []string{cmdListCommands, cmdSubnet4Get}; done.err != nil || !slices.Equal(done.sent, want) {
			t.Errorf("the refresh at the same instant sent %q, %v; want %q, nil", done.sent, done.err, want)
		}
	})
}

func TestTheTimeARefreshSpendsOnItsFirstCommandsLeavesLessForSubnet4Get(t *testing.T) {
	// A refresh's subnet4-get calls fit in what list-commands and the hash
	// left of the round's deadline, not in the round as a whole: a read that
	// judged them by the time left when the refresh started would start a
	// call the deadline cuts off, failing it and taking kea_up down. Of a
	// round of 1000 ms, list-commands takes 100 ms and each subnet4-get
	// 50 ms. With config-hash-get taking 750 ms the first subnet4-get starts
	// at 850 ms and the second at 900 ms, with exactly twice the first's
	// 50 ms left; with config-hash-get a millisecond slower the second has a
	// millisecond less, and is not sent.
	tests := []struct {
		name     string
		hashTook time.Duration
		wantIDs  []uint32
	}{
		{"time for a second call exactly", 750 * time.Millisecond, []uint32{1, 2}},
		{"a millisecond short of a second call", 751 * time.Millisecond, []uint32{1}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Arrange
				kea := newSubnetKea(t)
				kea.OnCall = func(command string) {
					switch command {
					case cmdListCommands:
						time.Sleep(100 * time.Millisecond)
					case cmdConfigHashGet:
						time.Sleep(testCase.hashTook)
					case cmdSubnet4Get:
						time.Sleep(50 * time.Millisecond)
					}
				}
				refresher := refresherOf(&subnetCache{}, true, clocktest.At(subnetTime))
				ctx := deadlineAfter(t, 1000*time.Millisecond)

				// Act
				done := refreshThrough(t, ctx, refresher, kea, logtest.QuietLogger)

				// Assert
				if ids := detailIDs(t, kea); done.err != nil || !slices.Equal(ids, testCase.wantIDs) {
					t.Errorf("the refresh asked for %v, %v; want %v, nil", ids, done.err, testCase.wantIDs)
				}
			})
		})
	}
}

func TestARefreshThatFailsEndsWithItsFailureRecorded(t *testing.T) {
	// A failed refresh must reach the round on the command that failed, so
	// that kea_command_up names it and the cache, if any, is reported as
	// stale; whichever command it is, the refresh ends there.
	refusal := errors.New("refused")
	tests := []struct {
		name    string
		command string
	}{
		{"list-commands", cmdListCommands},
		{"subnet4-list", cmdSubnet4List},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			kea.Errs = map[string]error{testCase.command: refusal}
			refresher := refresherOf(&subnetCache{}, false, clocktest.At(subnetTime))

			// Act
			done := refreshThrough(t, t.Context(), refresher, kea, logtest.QuietLogger)

			// Assert
			if !errors.Is(done.err, refusal) || done.sent[len(done.sent)-1] != testCase.command {
				t.Errorf("the refresh sent %q and ended with %v; want to end at %s, refused", done.sent, done.err, testCase.command)
			}
			if outcome := done.recorder.outcome(testCase.command); !outcome.metricsMissing() || !errors.Is(outcome.err, refusal) {
				t.Errorf("%s went %+v, want failed, refused", testCase.command, outcome)
			}
		})
	}
}
