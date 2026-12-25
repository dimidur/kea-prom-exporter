package collect

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Tests for read_turns.go: the paged reads of a round taking turns, shared
// by the time their calls take. The reads are fakes whose calls take a set
// time; the tests run in a synctest bubble, whose clock moves only when
// every goroutine in it is blocked, so a call's time is exact. The call
// times are those measured against Kea: about 0.6 ms for a subnet4-get and
// 9 ms for a page of 1000 leases.

const (
	// subnetCallTime is about how long Kea takes to answer subnet4-get.
	subnetCallTime = 600 * time.Microsecond
	// pageCallTime is about how long Kea takes to answer lease4-get-page
	// for a page of 1000 leases.
	pageCallTime = 9 * time.Millisecond
	// defaultRoundTime is about the time a round has by default: a
	// Prometheus timeout of 10 s less the scrape timeout offset and the
	// margin a round keeps to answer.
	defaultRoundTime = 9650 * time.Millisecond
	// moreCallsThanFit is more calls than any round of these tests has time
	// for: a fakeRead given it runs until the round stops it, and one that
	// a broken runner fails to stop ends the test with its calls spent
	// instead of growing without bound.
	moreCallsThanFit = 2 * int(defaultRoundTime/subnetCallTime)
)

// turnCall is one call a fakeRead sent: the read's name and when the call
// ended.
type turnCall struct {
	read  string
	ended time.Time
}

// fakeRead is a pagedRead named name whose every call takes callTime and
// appends a turnCall to calls. It has left calls left, which the tests set
// to moreCallsThanFit at most so that it always ends; with none left,
// readNext sends nothing and says none follows. It counts how often it is
// asked for a call and how often it finishes. Not safe for concurrent use.
type fakeRead struct {
	name     string
	callTime time.Duration
	left     int
	calls    *[]turnCall
	asked    int
	ended    bool
	finished int
}

// readNext sends a call, when one is left, as fakeRead describes. Asked
// again after it said none follows, in the same round or a later one, it
// panics, failing the test at once:
// a runner that kept asking a read with nothing due would otherwise spin
// until the test's timeout.
func (r *fakeRead) readNext(context.Context) bool {
	r.asked++
	if r.ended {
		panic(fmt.Sprintf("%s was asked for a call again after it said none follows", r.name))
	}
	if r.left > 0 {
		time.Sleep(r.callTime)
		*r.calls = append(*r.calls, turnCall{read: r.name, ended: time.Now()})
		r.left--
	}
	r.ended = r.left == 0
	return !r.ended
}

// finish counts a finish.
func (r *fakeRead) finish(chan<- prometheus.Metric) { r.finished++ }

// release does nothing: the round, not runInTurns, releases reads.
func (r *fakeRead) release() {}

// namesOf returns the read of each of calls, in order.
func namesOf(calls []turnCall) []string {
	names := make([]string, 0, len(calls))
	for _, call := range calls {
		names = append(names, call.read)
	}
	return names
}

func TestTheNextTurnGoesToTheReadThatHasUsedTheLeastTime(t *testing.T) {
	// Turns shared by time give each read the same time while both run;
	// a tie goes to the earlier read, the more important one, and a read
	// that has left is never picked again.
	tests := []struct {
		name   string
		used   []time.Duration
		left   []bool
		want   int
		wantOK bool
	}{
		{"the least time used", []time.Duration{pageCallTime, subnetCallTime}, []bool{false, false}, 1, true},
		{"a tie, to the earlier read", []time.Duration{pageCallTime, pageCallTime}, []bool{false, false}, 0, true},
		{"the least time used among those left", []time.Duration{0, pageCallTime}, []bool{true, false}, 1, true},
		{"every read left", []time.Duration{0, 0}, []bool{true, true}, 0, false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			turns := make([]readTurn, len(testCase.used))
			for i := range turns {
				turns[i] = readTurn{used: testCase.used[i], left: testCase.left[i]}
			}

			// Act
			next, ok := nextTurn(turns)

			// Assert
			if ok != testCase.wantOK || (ok && next != testCase.want) {
				t.Errorf("nextTurn = %d, %v; want %d, %v", next, ok, testCase.want, testCase.wantOK)
			}
		})
	}
}

func TestReadsOfEqualCallsTakeTurnsOneCallEach(t *testing.T) {
	// Two reads whose calls take the same time alternate, the first first:
	// read 1 page 1, read 2 page 1, read 1 page 2, and so on; a read that
	// ran to its end before the other started would leave the other only
	// what time is left.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		var calls []turnCall
		first := &fakeRead{name: "first", callTime: pageCallTime, left: 3, calls: &calls}
		second := &fakeRead{name: "second", callTime: pageCallTime, left: 3, calls: &calls}

		// Act
		runInTurns(t.Context(), []pagedRead{first, second})

		// Assert
		want := []string{"first", "second", "first", "second", "first", "second"}
		if names := namesOf(calls); !slices.Equal(names, want) {
			t.Errorf("the calls went %v, want %v", names, want)
		}
	})
}

func TestReadsShareTheRoundByTimeNotByCalls(t *testing.T) {
	// A read of fast calls and one of slow calls get the same time while
	// both run, not the same count of calls: by count, 9 ms lease pages
	// would take about 94% of the round from 0.6 ms subnet4-get calls.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		ctx := deadlineAfter(t, defaultRoundTime)
		var calls []turnCall
		details := &fakeRead{name: "details", callTime: subnetCallTime, left: moreCallsThanFit, calls: &calls}
		pages := &fakeRead{name: "pages", callTime: pageCallTime, left: 10, calls: &calls}

		// Act
		runInTurns(ctx, []pagedRead{details, pages})

		// Assert
		if pages.left != 0 {
			t.Fatalf("%d pages were left unread in a round with time for them", pages.left)
		}
		lastPage := 0
		for i, call := range calls {
			if call.read == "pages" {
				lastPage = i
			}
		}
		var detailsTime, pagesTime time.Duration
		for i, call := range calls[:lastPage+1] {
			if call.read == "pages" {
				pagesTime += pageCallTime
			} else {
				detailsTime += subnetCallTime
			}
			if gap := (detailsTime - pagesTime).Abs(); gap > pageCallTime {
				t.Fatalf("after call %d the reads had taken %v and %v, more than one page apart while both ran",
					i+1, detailsTime, pagesTime)
			}
		}
	})
}

func TestEveryReadSendsItsFirstCallBeforeAnySendsItsSecond(t *testing.T) {
	// Each read's first call goes early, while the round has the most time
	// left; a read whose first call waited for another read to use the
	// round up would start it with no time left, and it would be cut.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		var calls []turnCall
		reads := []pagedRead{
			&fakeRead{name: "pages", callTime: pageCallTime, left: 3, calls: &calls},
			&fakeRead{name: "details", callTime: subnetCallTime, left: 3, calls: &calls},
			&fakeRead{name: "slow", callTime: 50 * time.Millisecond, left: 3, calls: &calls},
		}

		// Act
		runInTurns(t.Context(), reads)

		// Assert
		if firsts := namesOf(calls)[:3]; !slices.Equal(slices.Sorted(slices.Values(firsts)), []string{"details", "pages", "slow"}) {
			t.Errorf("the first three calls were %v, want one of each read", firsts)
		}
	})
}

func TestAReadLeavesOnceItsNextCallNoLongerFitsAndTheOtherGoesOn(t *testing.T) {
	// A read stops when twice its last call's time is no longer left, so
	// none of its calls is cut by the deadline, and the other read goes on
	// with the time it leaves, until its own calls no longer fit.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		ctx := deadlineAfter(t, time.Second)
		deadline, _ := ctx.Deadline()
		var calls []turnCall
		pages := &fakeRead{name: "pages", callTime: pageCallTime, left: moreCallsThanFit, calls: &calls}
		details := &fakeRead{name: "details", callTime: subnetCallTime, left: moreCallsThanFit, calls: &calls}

		// Act
		runInTurns(ctx, []pagedRead{pages, details})
		leftAtEnd := time.Until(deadline)

		// Assert
		if len(calls) == 0 {
			t.Fatal("the turns sent no call")
		}
		last := calls[len(calls)-1]
		paged := slices.ContainsFunc(calls, func(call turnCall) bool { return call.read == "pages" })
		if last.read != "details" || !paged {
			t.Errorf("the last call was of %s, want details going on after the pages left", last.read)
		}
		if ended := last.ended; ended.After(deadline) || leftAtEnd >= callTimesLeft*subnetCallTime {
			t.Errorf("the turns ended with %v left, the last call ending at %v; want less than two subnet4-get left, none past the deadline %v",
				leftAtEnd, ended, deadline)
		}
	})
}

func TestAReadWithNothingDueLeavesTheTurns(t *testing.T) {
	// A read that says no call follows, having none due, ended or failed,
	// is not asked again in the round, and leaves its time to the others.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		var calls []turnCall
		idle := &fakeRead{name: "idle", left: 0, calls: &calls}
		busy := &fakeRead{name: "busy", callTime: pageCallTime, left: 3, calls: &calls}

		// Act
		runInTurns(t.Context(), []pagedRead{idle, busy})

		// Assert
		want := []string{"busy", "busy", "busy"}
		if names := namesOf(calls); !slices.Equal(names, want) || idle.asked != 1 {
			t.Errorf("the calls went %v and the idle read was asked %d times; want %v, asked once", names, idle.asked, want)
		}
	})
}

func TestASlowCallInOneRoundHoldsBackNoReadInTheNext(t *testing.T) {
	// Nothing is kept from one round to the next: a call that took more
	// than half of one round stops its read there, and the next round
	// still sends that read's first call. A time kept across rounds would
	// let one slow call stop the read for good, with no error.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		var calls []turnCall
		pages := &fakeRead{name: "pages", callTime: 600 * time.Millisecond, left: moreCallsThanFit, calls: &calls}
		runInTurns(deadlineAfter(t, time.Second), []pagedRead{pages})
		afterFirstRound := len(calls)
		pages.callTime = pageCallTime

		// Act
		runInTurns(deadlineAfter(t, time.Second), []pagedRead{pages})

		// Assert
		if afterFirstRound != 1 || len(calls) <= afterFirstRound {
			t.Errorf("the slow round sent %d calls and the next %d; want 1, then more",
				afterFirstRound, len(calls)-afterFirstRound)
		}
	})
}

func TestReadsWithNoDeadlineRunToTheirEnd(t *testing.T) {
	// A round without a deadline lets every read run until it ends, and
	// then each finishes once.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		var calls []turnCall
		first := &fakeRead{name: "first", callTime: pageCallTime, left: 4, calls: &calls}
		second := &fakeRead{name: "second", callTime: subnetCallTime, left: 2, calls: &calls}

		// Act
		runReads(context.Background(), []pagedRead{first, second}, nil)

		// Assert
		if first.left != 0 || second.left != 0 || first.finished != 1 || second.finished != 1 {
			t.Errorf("calls left %d and %d, finishes %d and %d; want 0, 0, 1, 1",
				first.left, second.left, first.finished, second.finished)
		}
	})
}
