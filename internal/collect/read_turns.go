package collect

// Paged reads taking turns within one round, shared by the time their calls
// take.
//
// One reason to change: how the round's paged reads share its time.

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// runReads runs reads in turns under ctx, as runInTurns does, then has each
// finish, sending to out the metrics of the scraper it reads for.
func runReads(ctx context.Context, reads []pagedRead, out chan<- prometheus.Metric) {
	runInTurns(ctx, reads)
	for _, read := range reads {
		read.finish(out)
	}
}

// readTurn is a paged read's place in the turns of one round: the time its
// calls have taken in the round, how long its last call took, and whether it
// has left the turns.
type readTurn struct {
	read     pagedRead
	used     time.Duration
	lastTook time.Duration
	left     bool
}

// nextTurn returns the index of the read in turns whose turn is next, and
// true: of those that have not left, the one whose calls have taken the least
// time, the earliest on a tie. It returns false when every read has left.
func nextTurn(turns []readTurn) (int, bool) {
	next := -1
	for i, turn := range turns {
		if !turn.left && (next < 0 || turn.used < turns[next].used) {
			next = i
		}
	}
	return next, next >= 0
}

// runInTurns runs reads, given in the order of their importance, in turns
// under ctx, each turn going to the read nextTurn picks. A read leaves the
// turns once its next call no longer fits before ctx's deadline, as
// nextCallFits judges it by the read's own last call, or once readNext says
// no call follows: none was due, the read ended, or a call failed. So the
// reads share the round by the time their calls take, not by their count,
// a read of slow calls and one of fast calls getting the same time while
// both run, and every read sends its first call before any sends its
// second. Nothing is kept from one round to the next: a slow call in one
// round holds back no read in the next. A call is timed on the clock
// nextCallFits reads the time left on.
func runInTurns(ctx context.Context, reads []pagedRead) {
	turns := make([]readTurn, len(reads))
	for i, read := range reads {
		turns[i].read = read
	}
	for i, ok := nextTurn(turns); ok; i, ok = nextTurn(turns) {
		turn := &turns[i]
		if !nextCallFits(ctx, turn.lastTook) {
			turn.left = true
			continue
		}
		started := time.Now()
		more := turn.read.readNext(ctx)
		turn.lastTook = time.Since(started)
		turn.used += turn.lastTook
		turn.left = !more
	}
}
