package collect

import (
	"slices"
	"testing"
	"time"
)

// Tests for lease_reader.go: when the next lease page is read, and from where.

// readerStart is the time a test's reader starts at.
var readerStart = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

// readWhole moves reader past a read of the whole table in pages pages, the
// last ending at end.
func readWhole(t *testing.T, reader *leaseReader, pages int, end time.Time) {
	t.Helper()
	for range pages - 1 {
		reader.advance(leasePage{leases: leasesAt(t, "192.0.2.1"), cursor: addressOf(t, "192.0.2.1")}, end)
	}
	reader.advance(leasePage{last: true}, end)
}

// dueAt counts the pages reader hands out at now, taking each one's turn, up
// to limit.
func dueAt(reader *leaseReader, now time.Time, limit int) int {
	due := 0
	for due < limit {
		if _, ok := reader.next(now); !ok {
			break
		}
		due++
	}
	return due
}

func TestOneHolderAtATimeHoldsTheReader(t *testing.T) {
	// The reader can be held by one at a time, and again once released.

	// Arrange
	reader := newLeaseReader(time.Minute, 10)
	first := reader.tryHold()

	// Act
	second := reader.tryHold()
	reader.release()
	afterRelease := reader.tryHold()

	// Assert
	if !first || second || !afterRelease {
		t.Errorf("tryHold = %v, then %v while held, then %v after release; want true, false, true", first, second, afterRelease)
	}
}

func TestThePagesOfAReadStartAtTheStartAndFollowEachOther(t *testing.T) {
	// A read of the table asks for the first page, then each page after the
	// last address of the one before, each with the reader's limit, and the
	// next read starts again from the start.

	// Arrange
	reader := newLeaseReader(time.Minute, 10)
	var requests []leasePageRequest

	// Act
	for _, page := range []leasePage{{cursor: addressOf(t, "192.0.2.12")}, {last: true}} {
		request, _ := reader.next(readerStart)
		requests = append(requests, request)
		reader.advance(page, readerStart)
	}
	nextRead, _ := reader.next(readerStart.Add(time.Minute))
	requests = append(requests, nextRead)

	// Assert
	want := []leasePageRequest{{limit: 10}, {after: addressOf(t, "192.0.2.12"), limit: 10}, {limit: 10}}
	if !slices.Equal(requests, want) {
		t.Errorf("requests = %+v, want %+v", requests, want)
	}
}

func TestAPageNotReadIsAskedForAgain(t *testing.T) {
	// A page handed out but never advanced past, because it failed, is the
	// one the next request asks for.

	// Arrange
	reader := newLeaseReader(time.Minute, 10)
	reader.advance(leasePage{cursor: addressOf(t, "192.0.2.12")}, readerStart)
	failed, _ := reader.next(readerStart)

	// Act
	again, _ := reader.next(readerStart)

	// Assert
	if again != failed {
		t.Errorf("asked for %+v after %+v failed, want it again", again, failed)
	}
}

func TestTheFirstReadIsNotPaced(t *testing.T) {
	// Before a read of the table has ended, the reader knows nothing of how
	// many pages one takes, so every page is due: the cache fills as fast
	// as it is read.

	// Arrange
	reader := newLeaseReader(time.Minute, 10)

	// Act
	due := dueAt(reader, readerStart, 1000)

	// Assert
	if due != 1000 {
		t.Errorf("%d pages due before the first read ended, want every one asked about", due)
	}
}

func TestALaterReadIsSpreadOverTheInterval(t *testing.T) {
	// After a read of four pages, the next read's pages come due one each
	// quarter of the interval: none as the read ends, one a quarter later,
	// and no second until the next quarter.

	// Arrange
	reader := newLeaseReader(4*time.Minute, 10)
	readWhole(t, reader, 4, readerStart)

	// Act
	atEnd := dueAt(reader, readerStart, 10)
	justBefore := dueAt(reader, readerStart.Add(time.Minute-time.Second), 10)
	aQuarterOn := dueAt(reader, readerStart.Add(time.Minute), 10)

	// Assert
	if atEnd != 0 || justBefore != 0 || aQuarterOn != 1 {
		t.Errorf("pages due: %d as the read ends, %d just before a quarter, %d at a quarter; want 0, 0, 1",
			atEnd, justBefore, aQuarterOn)
	}
}

func TestEachReadIsPacedByTheReadBeforeItAlone(t *testing.T) {
	// A read that took fewer pages than the one before sets the pace on its
	// own: after a read of four and then one of two, the next read's pages
	// come due one each half of the interval.

	// Arrange
	reader := newLeaseReader(4*time.Minute, 10)
	readWhole(t, reader, 4, readerStart)
	secondEnd := readerStart.Add(4 * time.Minute)
	dueAt(reader, secondEnd, 10)
	readWhole(t, reader, 2, secondEnd)

	// Act
	justBeforeHalf := dueAt(reader, secondEnd.Add(2*time.Minute-time.Second), 10)
	atHalf := dueAt(reader, secondEnd.Add(2*time.Minute), 10)

	// Assert
	if justBeforeHalf != 0 || atHalf != 1 {
		t.Errorf("pages due: %d just before half the interval, %d at half; want 0, 1", justBeforeHalf, atHalf)
	}
}

func TestAnIntervalOfNoTimeReadsWithoutPacing(t *testing.T) {
	// An interval of no time, or less, spreads a read over nothing: every
	// page of later reads is due at once, as before the first read ended.
	for _, interval := range []time.Duration{0, -time.Minute} {
		t.Run(interval.String(), func(t *testing.T) {
			// Arrange
			reader := newLeaseReader(interval, 10)
			readWhole(t, reader, 4, readerStart)

			// Act
			due := dueAt(reader, readerStart, 1000)

			// Assert
			if due != 1000 {
				t.Errorf("%d pages due as a read ended with an interval of %v, want every one asked about", due, interval)
			}
		})
	}
}

func TestAtMostOneReadIsDueAtOnce(t *testing.T) {
	// Pages left unread while nothing read them do not pile up past one
	// read of the table.

	// Arrange
	reader := newLeaseReader(4*time.Minute, 10)
	readWhole(t, reader, 4, readerStart)

	// Act
	due := dueAt(reader, readerStart.Add(time.Hour), 10)

	// Assert
	if due != 4 {
		t.Errorf("%d pages due an hour after the read, want one read of 4", due)
	}
}
